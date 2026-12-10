package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/tbxark/proxyforge/internal/graph"
	"github.com/tbxark/proxyforge/internal/store"
)

// newSSHKey writes an ed25519 key pair protected by a passphrase and returns the paths of both files.
func newSSHKey(t *testing.T, passphrase string) (private, public string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "test", []byte(passphrase))
	if err != nil {
		t.Fatal(err)
	}
	sshPub, _ := ssh.NewPublicKey(pub)
	dir := t.TempDir()
	private, public = filepath.Join(dir, "id"), filepath.Join(dir, "id.pub")
	if err := os.WriteFile(private, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(public, ssh.MarshalAuthorizedKey(sshPub), 0o644); err != nil {
		t.Fatal(err)
	}
	return private, public
}

func TestBackupEncryptsToThePublicKeyAndRestoreNeedsThePrivateOne(t *testing.T) {
	dir := home(t)
	private, public := newSSHKey(t, "pw")
	backups := t.TempDir()
	askPassphrase = func(string) ([]byte, error) { return []byte("pw"), nil }
	t.Cleanup(func() { askPassphrase = func(string) ([]byte, error) { return nil, os.ErrInvalid } })

	if err := store.Write(store.GraphPath(dir), graph.Sample()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.KeyPath(dir), []byte(`{"AUTH_TOKEN":"tok-0123456789abcdef"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(store.GraphPath(dir))

	if run(context.Background(), []string{"backup"}) == 0 {
		t.Fatal("a backup without a public key must fail")
	}
	if code := run(context.Background(), []string{"backup", "init", "--recipient", public, "--identity", private, "--out", backups + "/"}); code != 0 {
		t.Fatalf("init: %d", code)
	}
	if code := run(context.Background(), []string{"backup"}); code != 0 {
		t.Fatalf("backup: %d", code)
	}
	files, _ := filepath.Glob(filepath.Join(backups, "*.age"))
	if len(files) != 1 {
		t.Fatalf("backups: %v", files)
	}
	sealed, _ := os.ReadFile(files[0])
	if strings.Contains(string(sealed), "AUTH_TOKEN") || strings.Contains(string(sealed), "change-me") {
		t.Error("the backup is readable")
	}

	// Lose and change things, then restore.
	if err := os.Remove(store.GraphPath(dir)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.KeyPath(dir), []byte(`{"AUTH_TOKEN":"other-0123456789abcdef"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"backup", "restore", "--dry-run"}); code != 0 {
		t.Fatalf("dry run: %d", code)
	}
	if _, err := os.Stat(store.GraphPath(dir)); err == nil {
		t.Fatal("a dry run wrote a file")
	}
	if run(context.Background(), []string{"backup", "restore"}) == 0 {
		t.Fatal("restore must ask before it writes")
	}
	if _, err := os.Stat(store.GraphPath(dir)); err == nil {
		t.Fatal("restore wrote without confirmation")
	}
	if code := run(context.Background(), []string{"backup", "restore", "--yes"}); code != 0 {
		t.Fatalf("restore: %d", code)
	}
	if got, _ := os.ReadFile(store.GraphPath(dir)); string(got) != string(original) {
		t.Error("graph.json was not restored")
	}
	if got, _ := os.ReadFile(store.KeyPath(dir)); !strings.Contains(string(got), "tok") {
		t.Errorf("key.json = %s", got)
	}
	if old, _ := os.ReadFile(store.KeyPath(dir) + ".bak"); !strings.Contains(string(old), "other") {
		t.Error("the replaced key.json was not kept")
	}

	// A wrong passphrase restores nothing.
	askPassphrase = func(string) ([]byte, error) { return []byte("nope"), nil }
	_ = os.Remove(store.GraphPath(dir))
	if run(context.Background(), []string{"backup", "restore", "--yes"}) == 0 {
		t.Error("a wrong passphrase must fail")
	}
	if _, err := os.Stat(store.GraphPath(dir)); err == nil {
		t.Error("a failed restore wrote a file")
	}
}

func TestBackupInitRefusesABadKeyAndAnExistingFile(t *testing.T) {
	home(t)
	if run(context.Background(), []string{"backup", "init", "--recipient", "ssh-ed25519 notakey"}) == 0 {
		t.Error("a public key that does not parse was accepted")
	}
	_, public := newSSHKey(t, "pw")
	if run(context.Background(), []string{"backup", "init", "--recipient", public, "--out", "/tmp/x"}) != 0 {
		t.Fatal("init")
	}
	if run(context.Background(), []string{"backup", "init", "--recipient", public}) == 0 {
		t.Error("init must not replace backup.json silently")
	}
}

func TestBackupSubcommandsRejectUnrelatedFlags(t *testing.T) {
	dir := home(t)
	_, public := newSSHKey(t, "pw")
	outFile := filepath.Join(t.TempDir(), "b.age")
	if err := store.Write(store.GraphPath(dir), graph.Sample()); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"backup", "--dry-run", "--recipient", public, "--out", outFile}); code == 0 {
		t.Fatal("backup --dry-run must be refused instead of creating a real backup")
	}
	if _, err := os.Stat(outFile); err == nil {
		t.Fatal("backup --dry-run wrote an archive file")
	}
	if code := run(context.Background(), []string{"backup", "init", "--yes"}); code == 0 {
		t.Fatal("backup init --yes must be refused")
	}
}
