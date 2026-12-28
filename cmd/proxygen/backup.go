package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/tbxark/proxyforge/internal/backup"
	"github.com/tbxark/proxyforge/internal/store"
)

const backupUsage = `Usage: proxygen backup [command] [options]

Keeps the graph, configs, key and bundle settings in one file encrypted to an SSH public key (age):
making a backup needs no secret, the file can be put anywhere, and only the private key opens it.

Commands:
  (none)    Write an encrypted backup
  restore   Open a backup with the private key and put its files back
  init      Write backup settings (the public key, the private key file and where backups go)

Options (defaults from backup.json, backup.yaml or backup.yml in ~/.config/proxygen):
  --recipient <key>    SSH public key to encrypt to: the "ssh-ed25519 AAAA…" line, or the path of a .pub file
  --out <path>         a file (replaced each time), or a directory / path ending in "/" (a new file each time)
  --identity <file>    restore: the SSH private key (asks for its passphrase when it has one)
  --from <file>        restore: the backup (default: --out, or the newest .age file in it)
  --dry-run            restore: only say what would change
  --yes                restore: do not ask
  --force              init: replace existing backup settings`

type backupOptions struct {
	recipient, identity, out, from string
	dryRun, yes, force             bool
}

// askPassphrase reads the passphrase of an SSH private key from the terminal; tests replace it.
var askPassphrase = func(keyPath string) ([]byte, error) {
	stdin := int(os.Stdin.Fd())
	if !term.IsTerminal(stdin) {
		return nil, fmt.Errorf("%s is protected by a passphrase; run this in a terminal to type it", keyPath)
	}
	fmt.Fprintf(os.Stderr, "Passphrase for %s: ", keyPath)
	pass, err := term.ReadPassword(stdin)
	fmt.Fprintln(os.Stderr)
	return pass, err
}

func parseBackupFlags(name string, args []string) (*backupOptions, error) {
	o := &backupOptions{}
	fs := flag.NewFlagSet("backup "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	switch name {
	case "backup":
		fs.StringVar(&o.recipient, "recipient", "", "")
		fs.StringVar(&o.out, "out", "", "")
	case "restore":
		fs.StringVar(&o.identity, "identity", "", "")
		fs.StringVar(&o.out, "out", "", "")
		fs.StringVar(&o.from, "from", "", "")
		fs.BoolVar(&o.dryRun, "dry-run", false, "")
		fs.BoolVar(&o.yes, "yes", false, "")
		fs.BoolVar(&o.yes, "y", false, "")
	case "init":
		fs.StringVar(&o.recipient, "recipient", "", "")
		fs.StringVar(&o.identity, "identity", "", "")
		fs.StringVar(&o.out, "out", "", "")
		fs.BoolVar(&o.force, "force", false, "")
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q\n\n%s", fs.Arg(0), backupUsage)
	}
	return o, nil
}

// backupCommand is `proxygen backup`: encrypted backups of the configuration files.
func backupCommand(args []string) error {
	sub := "backup"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	if sub == "help" {
		fmt.Println(backupUsage)
		return nil
	}
	if sub != "backup" && sub != "restore" && sub != "init" {
		return fmt.Errorf("unknown backup command %q\n\n%s", sub, backupUsage)
	}
	o, err := parseBackupFlags(sub, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Println(backupUsage)
			return nil
		}
		return err
	}
	home, err := store.Home()
	if err != nil {
		return err
	}
	settingsPath := store.BackupSettingsPath(home)
	if sub == "init" {
		return backupInit(settingsPath, o)
	}
	settings, err := backup.ReadSettings(settingsPath)
	if err != nil {
		return err
	}
	for _, v := range []struct {
		value string
		into  *string
	}{{o.recipient, &settings.Recipient}, {o.identity, &settings.Identity}, {o.out, &settings.Out}} {
		if v.value != "" {
			*v.into = v.value
		}
	}
	if sub == "restore" {
		return restoreBackup(home, settings, o)
	}
	return makeBackup(home, settings)
}

func backupInit(path string, o *backupOptions) error {
	if _, err := os.Stat(path); err == nil && !o.force {
		return fmt.Errorf("%s already exists (edit it by hand, or pass --force to replace it)", path)
	}
	if o.recipient != "" {
		if _, err := backup.ParseRecipient(o.recipient); err != nil {
			return err
		}
	}
	if err := backup.WriteSettings(path, backup.Settings{Recipient: o.recipient, Identity: o.identity, Out: o.out}); err != nil {
		return err
	}
	fmt.Println("wrote", path)
	if o.recipient == "" || o.out == "" {
		fmt.Println("Fill in \"recipient\" (your SSH public key) and \"out\" (where backups go) before backing up.")
	}
	return nil
}

func makeBackup(home string, settings backup.Settings) error {
	if settings.Recipient == "" {
		return errors.New("no public key to encrypt to: set \"recipient\" in the backup settings or pass --recipient (\"proxygen backup init --recipient ~/.ssh/id_ed25519.pub --out <directory>\")")
	}
	recipient, err := backup.ParseRecipient(settings.Recipient)
	if err != nil {
		return err
	}
	files, missing, err := backup.Collect(home)
	if err != nil {
		return err
	}
	now := time.Now()
	target, err := backup.Target(settings.Out, now)
	if err != nil {
		return err
	}
	sealed, err := backup.Seal(files, now, recipient)
	if err != nil {
		return err
	}
	if err := backup.Write(target, sealed); err != nil {
		return err
	}
	fmt.Printf("backed up %s\n", strings.Join(backup.Names(files), ", "))
	if len(missing) > 0 {
		fmt.Printf("not there, so not backed up: %s\n", strings.Join(missing, ", "))
	}
	fmt.Printf("wrote %s (%d bytes); only the private key of the public key you gave can open it\n", target, len(sealed))
	return nil
}

func restoreBackup(home string, settings backup.Settings, o *backupOptions) error {
	if settings.Identity == "" {
		return errors.New("no private key to open the backup with: set \"identity\" in the backup settings or pass --identity (for example ~/.ssh/id_ed25519)")
	}
	from, err := backupSource(o.from, settings.Out)
	if err != nil {
		return err
	}
	sealed, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	identityPath := backup.ExpandHome(settings.Identity)
	identity, err := backup.LoadIdentity(identityPath, func() ([]byte, error) { return askPassphrase(identityPath) })
	if err != nil {
		return err
	}
	files, err := backup.Open(sealed, identity)
	if err != nil {
		return err
	}
	changes, err := backup.Plan(home, files)
	if err != nil {
		return err
	}
	fmt.Printf("backup %s:\n", from)
	todo := 0
	for _, c := range changes {
		fmt.Printf("  %-8s %s\n", c.Status, c.Name)
		if c.Status != "same" {
			todo++
		}
	}
	if todo == 0 {
		fmt.Println("Everything here is already what the backup holds.")
		return nil
	}
	if o.dryRun {
		fmt.Println("Dry run: nothing was changed.")
		return nil
	}
	if err := confirm(fmt.Sprintf("Write %d file(s) into %s? Files that differ are kept next to the new ones as .bak.", todo, home), o.yes); err != nil {
		return err
	}
	written, err := backup.Apply(home, changes)
	for _, name := range written {
		fmt.Println("wrote", filepath.Join(home, name))
	}
	return err
}

// backupSource is the backup to restore: --from, or the place backups go (a file itself, or the newest .age file in a directory).
func backupSource(from, out string) (string, error) {
	if from != "" {
		return backup.ExpandHome(from), nil
	}
	if out == "" {
		return "", errors.New("no backup to restore: pass --from <file>")
	}
	out = backup.ExpandHome(out)
	info, err := os.Stat(out)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return out, nil
	}
	matches, _ := filepath.Glob(filepath.Join(out, "*.age"))
	if len(matches) == 0 {
		return "", fmt.Errorf("no .age backup in %s", out)
	}
	slices.Sort(matches) // the names carry the time
	return matches[len(matches)-1], nil
}
