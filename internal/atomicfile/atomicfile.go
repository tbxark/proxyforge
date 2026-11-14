// Package atomicfile replaces files in one rename, so a reader never sees half of a write.
package atomicfile

import (
	"io/fs"
	"os"
	"path/filepath"
)

// Write puts data in path with the given permissions, creating the directory (owner-only) when it is missing. The data
// goes to a temporary file next to path first, which is then renamed over it; the temporary file never outlives a failure.
func Write(path string, data []byte, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".proxygen-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Chmod(perm); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
