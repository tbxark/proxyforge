package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tbxark/proxy/internal/core"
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

// WriteOutputs puts the generated files of the output nodes that have a directory on disk (all of them, or only
// those `want` accepts). It is all or nothing as far as planning goes: two nodes writing different content to the
// same file is an error found before anything is written. Files are replaced atomically and are owner-only, since
// they contain passwords; nothing else in the directories is touched.
func WriteOutputs(result *core.CompileResult, base string, want func(nodeID string) bool) ([]Written, error) {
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
		path := filepath.Join(dir, filepath.FromSlash(w.Name))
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
func WriteFiles(files []core.GeneratedFile, dir string) ([]string, error) {
	written := []string{}
	for _, f := range files {
		target := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := writeFile(target, f.Content); err != nil {
			return written, err
		}
		written = append(written, target)
	}
	return written, nil
}

func writeFile(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".proxygen-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.WriteString(text); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
