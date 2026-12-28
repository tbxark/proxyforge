// Package store keeps the user's configuration on disk: ~/.config/proxygen/.
package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/tbxark/proxyforge/internal/atomicfile"
	"github.com/tbxark/proxyforge/internal/configfile"
	"github.com/tbxark/proxyforge/internal/configs"
	"github.com/tbxark/proxyforge/internal/graph"
)

// Home is the directory holding everything proxygen saves: ~/.config/proxygen, or $PROXYGEN_HOME when set.
func Home() (string, error) {
	if dir := os.Getenv("PROXYGEN_HOME"); dir != "" {
		return filepath.Abs(dir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "proxygen"), nil
}

// GraphPath is the graph file inside home.
func GraphPath(home string) string { return configfile.Path(home, "graph") }

// OutDir is where `generate` writes by default.
func OutDir(home string) string { return filepath.Join(home, "out") }

// Revision changes whenever the file is rewritten; it detects concurrent edits between the web UI and an editor.
func Revision(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "missing"
	}
	return fmt.Sprintf("%d-%d", info.ModTime().UnixNano(), info.Size())
}

// Exists reports whether the graph file is there.
func Exists(path string) bool { return Revision(path) != "missing" }

// Read loads and normalises the graph file.
func Read(path string) (*graph.Graph, error) {
	data, err := configfile.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("graph file not found: %s (start the web UI with \"proxygen serve\" and draw one)", path)
	}
	if err != nil {
		return nil, err
	}
	g, err := graph.ParseGraph(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return g, nil
}

// ReadOrEmpty is Read, except that a missing file is an empty graph.
func ReadOrEmpty(path string) (*graph.Graph, error) {
	if !Exists(path) {
		return graph.EmptyGraph(), nil
	}
	return Read(path)
}

// Write replaces the file atomically. It holds passwords, so the directory and the file are owner-only.
func Write(path string, g *graph.Graph) error { return writeModel(path, graph.FormatGraph(g)) }

// KeyPath is the file with the bundle tokens (AUTH_TOKEN and the SPECIFIC_TOKEN of each folder) inside home.
func KeyPath(home string) string { return configfile.Path(home, "key") }

// BundleTextPath is the encrypted bundle that bundle-server serves, inside home.
func BundleTextPath(home string) string { return filepath.Join(home, "bundle.txt") }

// BundleSettingsPath is the bundle settings file (where the bundle is published) inside home.
func BundleSettingsPath(home string) string { return configfile.Path(home, "bundle") }

// BackupSettingsPath is the backup settings file (where backups go, and which SSH key they use) inside home.
func BackupSettingsPath(home string) string { return configfile.Path(home, "backup") }

// ConfigsPath is the configs file (templates and the canvas that fills them) inside home.
func ConfigsPath(home string) string { return configfile.Path(home, "configs") }

// ReadConfigs loads the configs file; a missing file is an empty canvas.
func ReadConfigs(path string) (*configs.ConfigSet, error) {
	data, err := configfile.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return configs.EmptyConfigs(), nil
	}
	if err != nil {
		return nil, err
	}
	set, err := configs.ParseConfigs(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return set, nil
}

// WriteConfigs replaces the configs file atomically. Templates and links can hold addresses and secrets: owner-only.
func WriteConfigs(path string, set *configs.ConfigSet) error {
	return writeModel(path, configs.FormatConfigs(set))
}

func writeModel(path, text string) error {
	data, err := configfile.Format(path, []byte(text))
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}

// ConfigsDir is the directory the configs are written to: the set's own `dir`, or `out/configs` in home.
func ConfigsDir(set *configs.ConfigSet, home string) (string, error) {
	if set.Dir == "" {
		return filepath.Join(OutDir(home), "configs"), nil
	}
	return ResolveDir(set.Dir, home)
}

// CacheDir holds what was fetched from subscription links.
func CacheDir(home string) string { return filepath.Join(home, "cache") }

// ErrRender marks a config that could not be rendered.
var ErrRender = errors.New("config did not render")

// WriteConfigOutputs puts the rendered configs in dir. Nothing is written when one of them failed to render, so a
// half-broken set never replaces good files.
func WriteConfigOutputs(outputs []configs.ConfigOutput, dir string) ([]string, error) {
	targets := make([]string, len(outputs))
	for i, o := range outputs {
		if o.Error != "" {
			return nil, fmt.Errorf("%s: %s: %w", o.Name, o.Error, ErrRender)
		}
		target, err := safeJoin(dir, o.Path)
		if err != nil {
			return nil, err
		}
		targets[i] = target
	}
	written := []string{}
	for i, o := range outputs {
		if err := writeFile(targets[i], o.Content); err != nil {
			return written, err
		}
		written = append(written, targets[i])
	}
	return written, nil
}
