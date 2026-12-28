package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"github.com/tbxark/proxyforge/internal/configfile"
)

// Settings is the backup settings file. Nothing in it is secret: a public key and two paths.
type Settings struct {
	// Recipient is the SSH public key backups are encrypted to: the key line, or the path of a .pub file.
	Recipient string `json:"recipient,omitempty"`
	// Identity is the SSH private key file that opens them again (read only when restoring).
	Identity string `json:"identity,omitempty"`
	// Out is where backups go: a file (overwritten each time) or a directory (a new file each time).
	Out string `json:"out,omitempty"`
}

// ReadSettings loads the backup settings file; a missing file is empty settings.
func ReadSettings(path string) (Settings, error) {
	data, err := configfile.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// WriteSettings replaces the backup settings file.
func WriteSettings(path string, s Settings) error {
	return configfile.Write(path, s)
}
