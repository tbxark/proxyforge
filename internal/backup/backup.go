// Package backup keeps the configuration files of ~/.config/proxygen in one encrypted file. They are encrypted with
// age to an SSH public key (the one you use for GitHub, say), so making a backup needs no secret at all, the result can
// be put anywhere (iCloud Drive, a private git repository, a USB stick), and only the holder of the matching private
// key can read it.
package backup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"filippo.io/age"
	"filippo.io/age/agessh"
	"filippo.io/age/armor"
	"golang.org/x/crypto/ssh"

	"github.com/tbxark/proxyforge/internal/atomicfile"
	"github.com/tbxark/proxyforge/internal/bundle"
	"github.com/tbxark/proxyforge/internal/configfile"
	"github.com/tbxark/proxyforge/internal/configs"
	"github.com/tbxark/proxyforge/internal/graph"
)

// Keep the active configuration of each kind, excluding local backup settings and generated files.
var bases = []string{"graph", "configs", "key", "bundle"}

// archive is what is encrypted: the files by name, and when they were taken.
type archive struct {
	Version   int               `json:"version"`
	CreatedAt string            `json:"createdAt"`
	Files     map[string]string `json:"files"`
}

// Collect stores the original names and bytes, including YAML comments.
func Collect(home string) (files map[string][]byte, missing []string, err error) {
	files = map[string][]byte{}
	for _, base := range bases {
		path := configfile.Path(home, base)
		name := filepath.Base(path)
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, name)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		files[name] = data
	}
	if len(files) == 0 {
		return nil, missing, fmt.Errorf("none of %s exists in %s; nothing to back up", strings.Join(missing, ", "), home)
	}
	return files, missing, nil
}

// Seal encrypts the files to the recipients, as armored text (so it also diffs and stores well in git).
func Seal(files map[string][]byte, now time.Time, recipients ...age.Recipient) ([]byte, error) {
	if len(recipients) == 0 {
		return nil, errors.New("no recipient to encrypt to")
	}
	a := archive{Version: 1, CreatedAt: now.UTC().Format(time.RFC3339), Files: map[string]string{}}
	for name, data := range files {
		a.Files[name] = string(data)
	}
	plain, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	armored := armor.NewWriter(&out)
	w, err := age.Encrypt(armored, recipients...)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(plain); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if err := armored.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Open decrypts what Seal made. A wrong key is an error, and so is damaged data (age authenticates everything).
func Open(sealed []byte, identities ...age.Identity) (map[string][]byte, error) {
	r, err := age.Decrypt(armor.NewReader(bytes.NewReader(sealed)), identities...)
	if err != nil {
		return nil, fmt.Errorf("cannot open the backup (is it the right private key?): %w", err)
	}
	plain, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var a archive
	if err := json.Unmarshal(plain, &a); err != nil {
		return nil, fmt.Errorf("the backup is not what proxygen writes: %w", err)
	}
	if a.Version != 1 {
		return nil, fmt.Errorf("unsupported backup version %d", a.Version)
	}
	files := map[string][]byte{}
	for name, content := range a.Files {
		if !isKept(name) {
			return nil, fmt.Errorf("unexpected file %q in the backup", name)
		}
		files[name] = []byte(content)
	}
	return files, nil
}

func isKept(name string) bool {
	for _, base := range bases {
		if slices.Contains(configfile.Names(base), name) {
			return true
		}
	}
	return false
}

// ParseRecipient reads an SSH public key: the line itself (`ssh-ed25519 AAAA…`) or the path of a .pub file.
func ParseRecipient(value string) (age.Recipient, error) {
	value = strings.TrimSpace(value)
	if !(strings.HasPrefix(value, "ssh-") && strings.ContainsAny(value, " \t")) {
		data, err := os.ReadFile(expandHome(value))
		if err != nil {
			return nil, fmt.Errorf("recipient %q is neither an SSH public key nor a readable file: %w", value, err)
		}
		var keyLine string
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			keyLine = line
			break
		}
		if keyLine == "" {
			return nil, fmt.Errorf("recipient file %q contains no SSH public key", value)
		}
		value = keyLine
	}
	r, err := agessh.ParseRecipient(value)
	if err != nil {
		return nil, fmt.Errorf("recipient: %w (only ssh-ed25519 and ssh-rsa public keys work)", err)
	}
	return r, nil
}

// LoadIdentity reads an SSH private key file. When the key is protected by a passphrase, passphrase is asked for it.
func LoadIdentity(path string, passphrase func() ([]byte, error)) (age.Identity, error) {
	pemBytes, err := os.ReadFile(expandHome(path))
	if err != nil {
		return nil, err
	}
	id, err := agessh.ParseIdentity(pemBytes)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		pub := missing.PublicKey
		if pub == nil {
			return nil, fmt.Errorf("%s is protected by a passphrase and has no public key to match it with", path)
		}
		return agessh.NewEncryptedSSHIdentity(pub, pemBytes, passphrase)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return id, nil
}

// ExpandHome turns a leading `~/` into the user's home directory.
func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

// ExpandHome is expandHome for callers that take paths from flags and settings.
func ExpandHome(path string) string { return expandHome(path) }

// Target is the file a backup is written to: out itself, or, when out is a directory (or ends with a slash), a new
// file in it named after the time.
func Target(out string, now time.Time) (string, error) {
	out = expandHome(out)
	if out == "" {
		return "", errors.New("no place to write the backup: set \"out\" in the backup settings or pass --out")
	}
	if info, err := os.Stat(out); (err == nil && info.IsDir()) || strings.HasSuffix(out, "/") {
		return filepath.Join(out, "proxygen-"+now.Format("20060102-150405")+".age"), nil
	}
	return out, nil
}

// Write stores the sealed backup, owner-only and in one rename.
func Write(path string, sealed []byte) error { return atomicfile.Write(path, sealed, 0o600) }

// Change is one file of a backup, compared with the file here.
type Change struct {
	Name    string
	Content []byte
	// Status is "new" (no such file here), "same" or "differs".
	Status string
}

// Plan checks that every file can be read by this tool, so a damaged copy never reaches the config directory, and
// compares each with the file in home. It fails when any file is not valid.
func Plan(home string, files map[string][]byte) ([]Change, error) {
	var changes []Change
	for _, base := range bases {
		var name string
		for _, candidate := range configfile.Names(base) {
			if _, ok := files[candidate]; ok {
				if name != "" {
					return nil, fmt.Errorf("backup contains both %s and %s", name, candidate)
				}
				name = candidate
			}
		}
		if name == "" {
			continue
		}
		content := files[name]
		if err := validate(name, content); err != nil {
			return nil, fmt.Errorf("the backup of %s is not usable: %w", name, err)
		}
		change := Change{Name: name, Content: content, Status: "new"}
		// A second extension could shadow the restored file or silently change the active key.
		path := configfile.Path(home, base)
		if current, err := os.ReadFile(path); err == nil {
			if filepath.Base(path) != name {
				return nil, fmt.Errorf("cannot restore %s alongside %s: move the existing file first", name, path)
			}
			change.Status = "differs"
			if bytes.Equal(current, content) {
				change.Status = "same"
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		changes = append(changes, change)
	}
	if len(changes) == 0 {
		return nil, errors.New("the backup holds no files")
	}
	return changes, nil
}

func validate(name string, data []byte) error {
	data, err := configfile.JSON(name, data)
	if err != nil {
		return err
	}
	switch strings.TrimSuffix(name, filepath.Ext(name)) {
	case "graph":
		_, err = graph.ParseGraph(data)
	case "configs":
		_, err = configs.ParseConfigs(data)
	case "key":
		_, err = bundle.ParseKey(data)
	case "bundle":
		_, err = bundle.ParseSettings(data)
	}
	return err
}

// Apply writes the files that are new or differ, owner-only and in one rename. A file it replaces is kept next to it
// as <name>.bak, so a restore can be taken back. It returns the names it wrote.
func Apply(home string, changes []Change) ([]string, error) {
	var written []string
	for _, c := range changes {
		if c.Status == "same" {
			continue
		}
		path := filepath.Join(home, c.Name)
		if c.Status == "differs" {
			current, err := os.ReadFile(path)
			if err != nil {
				return written, err
			}
			if err := atomicfile.Write(path+".bak", current, 0o600); err != nil {
				return written, err
			}
		}
		if err := atomicfile.Write(path, c.Content, 0o600); err != nil {
			return written, err
		}
		written = append(written, c.Name)
	}
	return written, nil
}

// Names lists the files of a backup, sorted.
func Names(files map[string][]byte) []string {
	return slices.Sorted(maps.Keys(files))
}
