package bundle

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// Entry is one file inside an unpacked bundle. When Protected is true, Content is encrypted with a SPECIFIC_TOKEN
// and must be decrypted with a query token before serving.
type Entry struct {
	Content   string `json:"content"`
	Protected bool   `json:"protected,omitempty"`
}

// Pack encrypts the folder dir. Each file is keyed by its slash-separated path
// relative to dir. A file whose path starts with a SPECIFIC_TOKEN prefix is encrypted with that token first; all the
// files, encrypted or not, are then encrypted together with AUTH_TOKEN. It returns the text and the sorted file paths.
func Pack(dir string, key Key) (text string, files []string, err error) {
	if err := key.Validate(); err != nil {
		return "", nil, err
	}
	names, err := Files(dir)
	if err != nil {
		return "", nil, err
	}
	entries := make(map[string]Entry, len(names))
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return "", nil, err
		}
		entry := Entry{Content: string(data)}
		if token, ok := key.specificFor(name); ok {
			if entry.Content, err = Encrypt(entry.Content, token); err != nil {
				return "", nil, err
			}
			entry.Protected = true
		}
		entries[name] = entry
	}
	body, err := jsonobj.Compact(entries)
	if err != nil {
		return "", nil, err
	}
	text, err = Encrypt(string(body), key.AuthToken)
	if err != nil {
		return "", nil, err
	}
	return text, names, nil
}

// Files returns the regular files under dir, sorted, as slash-separated paths. Symlinks are followed and hidden files
// and directories (such as .DS_Store or .git) are skipped.
func Files(dir string) ([]string, error) {
	var names []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != dir && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	return names, nil
}

// Unpack is the reverse of Pack for the outer layer: it returns the file map with the specific layer still encrypted.
func Unpack(text, authToken string) (map[string]Entry, error) {
	raw, err := Decrypt(text, authToken)
	if err != nil {
		return nil, err
	}
	var entries map[string]Entry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, err
	}
	return entries, nil
}
