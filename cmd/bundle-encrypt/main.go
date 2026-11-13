// bundle-encrypt packs ~/.config/proxygen/out into one encrypted text file for bundle-server to read. The keys are read
// from ~/.config/proxygen/key.json; when that file does not exist it is created from the folder structure. It then
// prints a table with the address of every file.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/tbxark/proxy/internal/bundle"
	"github.com/tbxark/proxy/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	home, err := store.Home()
	if err != nil {
		return err
	}
	keyPath := flag.String("key", filepath.Join(home, "key.json"), "key file; created when missing")
	in := flag.String("in", store.OutDir(home), "folder to encrypt")
	out := flag.String("out", filepath.Join(home, "bundle.txt"), "encrypted text for bundle-server")
	base := flag.String("base", "https://nodes.tbxark.cn", "public address of bundle-server, used in the table")
	flag.Parse()

	key, created, err := bundle.LoadOrCreateKey(*keyPath, *in)
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintf(os.Stderr, "created %s (new random tokens; copy the old ones in if clients already use them)\n", *keyPath)
	}
	missing, err := bundle.MissingTokens(key, *in)
	if err != nil {
		return err
	}
	for _, name := range missing {
		fmt.Fprintf(os.Stderr, "warning: %s/ has no SPECIFIC_TOKEN in %s; its files are encrypted only by AUTH_TOKEN\n", name, *keyPath)
	}

	text, files, err := bundle.Pack(*in, key)
	if err != nil {
		return err
	}
	if err := bundle.WriteText(*out, text); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "encrypted %d files from %s into %s\n\n", len(files), *in, *out)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PATH\tURL")
	for _, link := range bundle.Links(*base, key, files) {
		fmt.Fprintf(w, "%s\t%s\n", link.Path, link.URL)
	}
	return w.Flush()
}
