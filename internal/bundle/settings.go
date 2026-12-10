package bundle

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/tbxark/proxyforge/internal/atomicfile"
)

// DefaultRemotePath is where the bundle server reads the encrypted text (see the systemd unit in deploy/bundle).
const DefaultRemotePath = "/etc/proxygen/bundle.txt"

var sshHostRe = regexp.MustCompile(`^[A-Za-z0-9_][\w.@:-]*$`)

// Settings is bundle.json: where the encrypted bundle is published. Nothing in it is secret (the tokens are in key.json).
type Settings struct {
	// Host is the ssh alias (from ~/.ssh/config) of the machine that runs bundle-server.
	Host string `json:"host,omitempty"`
	// URL is the public address of bundle-server, the start of every link.
	URL string `json:"url,omitempty"`
	// RemotePath is the text file bundle-server reloads; empty means DefaultRemotePath.
	RemotePath string `json:"remotePath,omitempty"`
	// AfterUpdate are shell commands that run on this machine, in order, after the new bundle is on the server (for
	// example, to refresh an external resource in Surge). The first failure stops the list.
	AfterUpdate []string `json:"afterUpdate,omitempty"`
}

// ReadSettings loads bundle.json; a missing file is empty settings.
func ReadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	s, err := ParseSettings(data)
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// ParseSettings reads the text of bundle.json.
func ParseSettings(data []byte) (Settings, error) {
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, err
	}
	if err := s.Validate(); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// WriteSettings replaces bundle.json.
func WriteSettings(path string, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, append(data, '\n'), 0o600)
}

// Validate refuses values that cannot be used safely: an ssh alias that could be read as an option, a remote path that
// is not absolute, an address that is not http(s).
func (s Settings) Validate() error {
	if s.Host != "" && !sshHostRe.MatchString(s.Host) {
		return fmt.Errorf("%q is not a valid ssh host alias", s.Host)
	}
	if s.RemotePath != "" && (!strings.HasPrefix(s.RemotePath, "/") || strings.ContainsAny(s.RemotePath, "\x00\r\n") || strings.HasSuffix(s.RemotePath, "/")) {
		return fmt.Errorf("remotePath %q must be an absolute path to a file", s.RemotePath)
	}
	if s.URL != "" {
		if u, err := url.Parse(s.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("url %q must be an http(s) address", s.URL)
		}
	}
	for i, command := range s.AfterUpdate {
		if strings.TrimSpace(command) == "" {
			return fmt.Errorf("afterUpdate[%d] is empty", i)
		}
	}
	return nil
}

// Remote is the path to publish to, with the default filled in.
func (s Settings) Remote() string {
	if s.RemotePath == "" {
		return DefaultRemotePath
	}
	return s.RemotePath
}
