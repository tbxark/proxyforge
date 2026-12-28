package bundle

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tbxark/proxyforge/internal/configfile"
)

// MinTokenLength requires high-entropy bundle tokens (at least 16 chars) because keys are derived with fast HKDF-SHA256.
const MinTokenLength = 16

// Key holds bundle tokens. AUTH_TOKEN encrypts the whole bundle (and is the first URL
// segment), and each SPECIFIC_TOKEN, keyed by a folder prefix such as "server/", encrypts the files under that folder.
type Key struct {
	AuthToken     string            `json:"AUTH_TOKEN"`
	SpecificToken map[string]string `json:"SPECIFIC_TOKEN"`
}

// Validate checks that AUTH_TOKEN and every non-empty SPECIFIC_TOKEN meet MinTokenLength.
func (k Key) Validate() error {
	if k.AuthToken == "" {
		return errors.New("AUTH_TOKEN is empty")
	}
	if len(k.AuthToken) < MinTokenLength {
		return fmt.Errorf("AUTH_TOKEN must be at least %d characters (use random tokens, not short passwords)", MinTokenLength)
	}
	for prefix, token := range k.SpecificToken {
		if token != "" && len(token) < MinTokenLength {
			return fmt.Errorf("SPECIFIC_TOKEN[%q] must be at least %d characters", prefix, MinTokenLength)
		}
	}
	return nil
}

// ParseKey reads the text of a key file.
func ParseKey(data []byte) (Key, error) {
	var key Key
	if err := json.Unmarshal(data, &key); err != nil {
		return Key{}, err
	}
	if err := key.Validate(); err != nil {
		return Key{}, err
	}
	return key, nil
}

// LoadOrCreateKey reads the key file. When it does not exist, a new one is written next to it: a random AUTH_TOKEN and a
// random SPECIFIC_TOKEN for every top-level folder of dir. created reports which of the two happened.
func LoadOrCreateKey(path, dir string) (key Key, created bool, err error) {
	data, err := configfile.Read(path)
	if err == nil {
		if key, err = ParseKey(data); err != nil {
			return Key{}, false, fmt.Errorf("%s: %w", path, err)
		}
		return key, false, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return Key{}, false, err
	}
	key, err = generateKey(dir)
	if err != nil {
		return Key{}, false, err
	}
	if err := writeKey(path, key); err != nil {
		return Key{}, false, err
	}
	return key, true, nil
}

// MissingTokens lists the top-level folders of dir that have no SPECIFIC_TOKEN. Their files are still encrypted, but
// only by AUTH_TOKEN, so anyone holding the auth token can read them.
func MissingTokens(key Key, dir string) ([]string, error) {
	folders, err := topFolders(dir)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, name := range folders {
		if _, ok := key.specificFor(name + "/"); !ok {
			missing = append(missing, name)
		}
	}
	return missing, nil
}

// specificFor returns the token of the longest non-empty prefix that name starts with.
func (k Key) specificFor(name string) (string, bool) {
	best := ""
	for prefix, token := range k.SpecificToken {
		if token == "" {
			continue
		}
		if strings.HasPrefix(name, prefix) && len(prefix) > len(best) {
			best = prefix
		}
	}
	if best == "" {
		return "", false
	}
	return k.SpecificToken[best], true
}

func generateKey(dir string) (Key, error) {
	folders, err := topFolders(dir)
	if err != nil {
		return Key{}, err
	}
	auth, err := randomToken()
	if err != nil {
		return Key{}, err
	}
	key := Key{AuthToken: auth, SpecificToken: make(map[string]string, len(folders))}
	for _, name := range folders {
		token, err := randomToken()
		if err != nil {
			return Key{}, err
		}
		key.SpecificToken[name+"/"] = token
	}
	return key, nil
}

// writeKey creates the file owner-only and refuses to overwrite one that appeared in the meantime.
func writeKey(path string, key Key) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := configfile.Marshal(path, key)
	if err != nil {
		return err
	}
	// The whole file is written beside the destination and linked into place. A short write never leaves a key file that later loads refuse to replace.
	temp, err := os.CreateTemp(filepath.Dir(path), ".key-*.tmp")
	if err != nil {
		return err
	}
	tmpName := temp.Name()
	defer os.Remove(tmpName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Link(tmpName, path)
}

func topFolders(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

func randomToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
