// Package deploy builds the shell scripts that put a config file on a Docker host and keep its firewall (ufw) in step.
// They are plain strings so they can be unit-tested, printed by a dry run, and executed over ssh (or locally in tests)
// with the same semantics.
package deploy

import (
	"strings"
)

// DeployTarget is one file to put on a server and the container to restart for it.
type DeployTarget struct {
	Label      string `json:"label"`
	RemotePath string `json:"remotePath"`
	Container  string `json:"container"`
	Content    string `json:"content"`
	// Check runs `sing-box check` (inside an image of the running container) on the uploaded file before applying it.
	Check bool `json:"check"`
	// Version is the command that prints the version of the program in the container, e.g. `sing-box version`.
	Version string `json:"version,omitempty"`
}

// Shq is POSIX single-quote escaping.
func Shq(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func NewPath(remotePath string) string    { return remotePath + ".new" }
func BackupPath(remotePath string) string { return remotePath + ".bak" }

func dirnameOf(path string) string {
	i := strings.LastIndex(path, "/")
	if i < 1 {
		return "/"
	}
	return path[:i]
}

func lines(l ...string) string { return strings.Join(l, "\n") }
