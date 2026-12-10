package main

import (
	"fmt"
	"os"

	"golang.org/x/term"

	"github.com/tbxark/proxyforge/internal/graph"
)

// askSudoPassword asks for the sudo password when a selected server runs its commands with sudo. The answer stays in
// memory for this command; it is never written anywhere. Without a terminal (or an empty answer) it is "", which means
// passwordless sudo.
func askSudoPassword(plan []graph.Deployment) string {
	var names []string
	for _, d := range plan {
		if d.Sudo {
			names = append(names, d.Server)
		}
	}
	if len(names) == 0 || !term.IsTerminal(int(os.Stdin.Fd())) {
		return ""
	}
	fmt.Fprintf(os.Stderr, "sudo password for %v (not saved; empty = passwordless sudo): ", names)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return ""
	}
	return string(b)
}
