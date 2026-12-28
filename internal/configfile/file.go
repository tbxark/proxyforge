// Package configfile handles the disk format shared by proxygen's local settings.
// The model parsers and web API always use JSON.
package configfile

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tbxark/proxyforge/internal/atomicfile"
)

// Names lists the supported names for a configuration in lookup order.
func Names(base string) []string {
	return []string{base + ".json", base + ".yaml", base + ".yml"}
}

// Path looks for an existing file in preference order, defaulting to JSON.
// An inaccessible file must surface an error on read, not silently select another.
func Path(home, base string) string {
	for _, name := range Names(base) {
		path := filepath.Join(home, name)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return path
		}
	}
	return filepath.Join(home, base+".json")
}

func isYAML(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".yaml" || ext == ".yml"
}

// Read returns JSON for the model parser, preserving filesystem errors.
func Read(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return JSON(path, data)
}

// JSON also handles files held in an encrypted backup.
func JSON(path string, data []byte) ([]byte, error) {
	if !isYAML(path) {
		return data, nil
	}
	out, err := DecodeYAML(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out, nil
}

// Format converts already formatted JSON only when the destination is YAML.
func Format(path string, data []byte) ([]byte, error) {
	if !isYAML(path) {
		return data, nil
	}
	return EncodeYAML(data)
}

func Marshal(path string, value any) ([]byte, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return Format(path, append(data, '\n'))
}

func Write(path string, value any) error {
	data, err := Marshal(path, value)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}
