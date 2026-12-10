package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tbxark/proxyforge/internal/atomicfile"
	"github.com/tbxark/proxyforge/internal/graph"
)

// Written is one file put on disk by WriteOutputs.
type Written struct {
	NodeID string `json:"nodeId"`
	Path   string `json:"path"`
}

// ResolveDir turns an output directory as typed into an absolute path: `~` is the user's home, and a relative path is
// relative to `base` (the directory of the graph file, ~/.config/proxygen by default), never to wherever the program
// happened to be started.
func ResolveDir(dir, base string) (string, error) {
	switch {
	case dir == "~" || strings.HasPrefix(dir, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
	case !filepath.IsAbs(dir):
		dir = filepath.Join(base, dir)
	}
	return filepath.Clean(dir), nil
}

func safeJoin(baseDir, relSlash string) (string, error) {
	if relSlash == "" || strings.HasPrefix(relSlash, "/") || strings.HasSuffix(relSlash, "/") || strings.Contains(relSlash, "\\") {
		return "", fmt.Errorf("invalid output path %q", relSlash)
	}
	rel := filepath.FromSlash(relSlash)
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return "", fmt.Errorf("invalid output path %q", relSlash)
	}
	base := filepath.Clean(baseDir)
	target := filepath.Join(base, rel)
	r, err := filepath.Rel(base, target)
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("output path %q escapes target directory %q", relSlash, baseDir)
	}
	return target, nil
}

// WriteOutputs puts the generated files of the output nodes that have a directory on disk (all of them, or only
// those `want` accepts). It is all or nothing as far as planning goes: two nodes writing different content to the
// same file is an error found before anything is written. Files are replaced atomically and are owner-only, since
// they contain passwords; nothing else in the directories is touched.
func WriteOutputs(result *graph.CompileResult, base string, want func(nodeID string) bool) ([]Written, error) {
	content := map[string]string{}
	for _, f := range result.Files {
		content[f.Path] = f.Content
	}
	type job struct {
		node, path, text string
	}
	var plan []job
	seen := map[string]string{}
	for _, w := range result.Writes {
		if want != nil && !want(w.NodeID) {
			continue
		}
		dir, err := ResolveDir(w.Dir, base)
		if err != nil {
			return nil, err
		}
		path, err := safeJoin(dir, w.Name)
		if err != nil {
			return nil, err
		}
		text := content[w.Source]
		if previous, ok := seen[path]; ok {
			if previous != text {
				return nil, fmt.Errorf("two outputs would write different content to %s", path)
			}
			continue
		}
		seen[path] = text
		plan = append(plan, job{w.NodeID, path, text})
	}
	written := []Written{}
	for _, j := range plan {
		if err := writeFile(j.path, j.text); err != nil {
			return written, err
		}
		written = append(written, Written{NodeID: j.node, Path: j.path})
	}
	return written, nil
}

// WriteFiles puts every generated file in dir (a file's Path, which uses `/`, is relative to it), replacing what is
// there atomically; the files hold passwords, so they are owner-only. It returns the paths written.
func WriteFiles(files []graph.GeneratedFile, dir string) ([]string, error) {
	targets := make([]string, len(files))
	for i, f := range files {
		target, err := safeJoin(dir, f.Path)
		if err != nil {
			return nil, err
		}
		targets[i] = target
	}
	written := []string{}
	for i, f := range files {
		if err := writeFile(targets[i], f.Content); err != nil {
			return written, err
		}
		written = append(written, targets[i])
	}
	return written, nil
}

func writeFile(path, text string) error { return atomicfile.Write(path, []byte(text), 0o600) }
