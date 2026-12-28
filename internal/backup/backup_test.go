package backup

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/tbxark/proxyforge/internal/configs"
	"github.com/tbxark/proxyforge/internal/graph"
)

// sshKey writes a new ed25519 key pair the way ssh-keygen does (the private key protected by passphrase when it is
// not empty) and returns the paths of the private and the public file, and the public key line.
func sshKey(t *testing.T, dir, name, passphrase string) (private, public, line string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var block *pem.Block
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(priv, "test")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "test", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	line = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
	private, public = filepath.Join(dir, name), filepath.Join(dir, name+".pub")
	if err := os.WriteFile(private, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(public, []byte(line+" test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return private, public, line
}

func validFiles() map[string][]byte {
	return map[string][]byte{
		"graph.json":   []byte(graph.FormatGraph(graph.Sample())),
		"configs.json": []byte(configs.FormatConfigs(configs.EmptyConfigs())),
		"key.json":     []byte(`{"AUTH_TOKEN":"auth-0123456789abcdef","SPECIFIC_TOKEN":{"server/":"spec-0123456789abcdef"}}`),
		"bundle.json":  []byte(`{"host":"nodes","url":"https://nodes.example.com"}`),
	}
}

func writeHome(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestSealOpensWithThePrivateKeyOfThePublicKeyAndNoOther(t *testing.T) {
	dir := t.TempDir()
	private, public, line := sshKey(t, dir, "mine", "")
	otherPrivate, _, _ := sshKey(t, dir, "other", "")
	files := validFiles()

	// The recipient can be given as the key line or as the .pub file.
	for _, value := range []string{line, public} {
		recipient, err := ParseRecipient(value)
		if err != nil {
			t.Fatal(err)
		}
		sealed, err := Seal(files, time.Now(), recipient)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(sealed), "-----BEGIN AGE ENCRYPTED FILE-----") {
			t.Errorf("not armored: %.40s", sealed)
		}
		for _, secret := range []string{"AUTH_TOKEN", "change-me", "nodes.example.com"} {
			if strings.Contains(string(sealed), secret) {
				t.Errorf("%q is readable in the backup", secret)
			}
		}
		id, err := LoadIdentity(private, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Open(sealed, id)
		if err != nil || string(got["key.json"]) != string(files["key.json"]) || len(got) != 4 {
			t.Fatalf("opened %v, %v", Names(got), err)
		}
		wrong, err := LoadIdentity(otherPrivate, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Open(sealed, wrong); err == nil {
			t.Error("another key opened the backup")
		}
		damaged := []byte(strings.Replace(string(sealed), "\n", "\nA", 4))
		if _, err := Open(damaged, id); err == nil {
			t.Error("a damaged backup was accepted")
		}
	}
}

func TestAKeyWithAPassphraseAsksForItAndRefusesAWrongOne(t *testing.T) {
	dir := t.TempDir()
	private, _, line := sshKey(t, dir, "protected", "correct horse")
	recipient, _ := ParseRecipient(line)
	sealed, err := Seal(validFiles(), time.Now(), recipient)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	id, err := LoadIdentity(private, func() ([]byte, error) { asked++; return []byte("correct horse"), nil })
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Open(sealed, id); err != nil || len(got) != 4 || asked != 1 {
		t.Fatalf("opened %d files, %v, asked %d times", len(got), err, asked)
	}
	id, _ = LoadIdentity(private, func() ([]byte, error) { return []byte("wrong"), nil })
	if _, err := Open(sealed, id); err == nil {
		t.Error("a wrong passphrase opened the backup")
	}
}

func TestParseRecipientRefusesWhatIsNotAnSSHPublicKey(t *testing.T) {
	for _, bad := range []string{"", "age1qqqq", "ssh-ed25519 AAAA", filepath.Join(t.TempDir(), "missing.pub")} {
		if _, err := ParseRecipient(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err := Seal(validFiles(), time.Now()); err == nil {
		t.Error("sealing to nobody must fail")
	}
}

func TestCollectTakesTheFilesThatExist(t *testing.T) {
	files := validFiles()
	delete(files, "bundle.json")
	got, missing, err := Collect(writeHome(t, files))
	if err != nil || len(got) != 3 || len(missing) != 1 || missing[0] != "bundle.json" {
		t.Fatalf("collected %v, missing %v, %v", Names(got), missing, err)
	}
	if _, _, err := Collect(t.TempDir()); err == nil {
		t.Error("an empty directory has nothing to back up")
	}
}

func TestTargetIsTheFileOrANewFileInTheDirectory(t *testing.T) {
	now := time.Date(2026, 11, 14, 15, 4, 5, 0, time.UTC)
	dir := t.TempDir()
	for out, want := range map[string]string{
		dir:                           filepath.Join(dir, "proxygen-20261114-150405.age"),
		filepath.Join(dir, "x") + "/": filepath.Join(dir, "x", "proxygen-20261114-150405.age"),
		filepath.Join(dir, "p.age"):   filepath.Join(dir, "p.age"),
	} {
		if got, err := Target(out, now); err != nil || got != want {
			t.Errorf("Target(%q) = %q, %v; want %q", out, got, err, want)
		}
	}
	if _, err := Target("", now); err == nil {
		t.Error("no place to write")
	}
}

func TestPlanComparesWithWhatIsHereAndApplyKeepsReplacedFiles(t *testing.T) {
	files := validFiles()
	home := writeHome(t, map[string][]byte{"graph.json": files["graph.json"], "key.json": []byte(`{"AUTH_TOKEN":"local-0123456789abcdef"}`)})
	changes, err := Plan(home, files)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range changes {
		got[c.Name] = c.Status
	}
	want := map[string]string{"graph.json": "same", "configs.json": "new", "key.json": "differs", "bundle.json": "new"}
	for name, status := range want {
		if got[name] != status {
			t.Fatalf("statuses %v, want %v", got, want)
		}
	}
	written, err := Apply(home, changes)
	if err != nil || len(written) != 3 {
		t.Fatalf("written %v, %v", written, err)
	}
	for name, content := range files {
		data, _ := os.ReadFile(filepath.Join(home, name))
		if string(data) != string(content) {
			t.Errorf("%s was not restored", name)
		}
		if info, _ := os.Stat(filepath.Join(home, name)); info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v", name, info.Mode().Perm())
		}
	}
	if old, _ := os.ReadFile(filepath.Join(home, "key.json.bak")); string(old) != `{"AUTH_TOKEN":"local-0123456789abcdef"}` {
		t.Errorf("the replaced key.json was not kept: %q", old)
	}
	if _, err := os.Stat(filepath.Join(home, "graph.json.bak")); err == nil {
		t.Error("an unchanged file must not be rewritten")
	}
}

func TestPlanRefusesUnusableFilesBeforeAnythingIsWritten(t *testing.T) {
	for name, broken := range map[string]string{
		"graph.json":   `{"version": 3}`,
		"configs.json": `{`,
		"key.json":     `{"AUTH_TOKEN":""}`,
		"bundle.json":  `{"host":"-oProxyCommand=x"}`,
	} {
		files := validFiles()
		files[name] = []byte(broken)
		if _, err := Plan(t.TempDir(), files); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: a broken file was accepted (%v)", name, err)
		}
	}
}

func TestOpenRefusesFilesThatAreNotPartOfABackup(t *testing.T) {
	dir := t.TempDir()
	private, _, line := sshKey(t, dir, "k", "")
	recipient, _ := ParseRecipient(line)
	sealed, _ := Seal(map[string][]byte{"../../.ssh/authorized_keys": []byte("x")}, time.Now(), recipient)
	id, _ := LoadIdentity(private, nil)
	if _, err := Open(sealed, id); err == nil {
		t.Error("a path outside the config directory was accepted")
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.json")
	if got, err := ReadSettings(path); err != nil || got != (Settings{}) {
		t.Fatalf("missing file: %+v, %v", got, err)
	}
	want := Settings{Recipient: "~/.ssh/main.pub", Identity: "~/.ssh/main", Out: "~/Backups/"}
	if err := WriteSettings(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadSettings(path); err != nil || got != want {
		t.Fatalf("read %+v, %v", got, err)
	}
}

func TestParseRecipientHandlesCommentsBlankLinesAndSSHPrefixedFilenames(t *testing.T) {
	dir := t.TempDir()
	_, _, line := sshKey(t, dir, "k", "")
	pubPath := filepath.Join(dir, "ssh-backup.pub")
	content := "\n# backup key\n   \n" + line + "\n# trailing\n"
	if err := os.WriteFile(pubPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if _, err := ParseRecipient("ssh-backup.pub"); err != nil {
		t.Fatalf("ParseRecipient(ssh-backup.pub) failed: %v", err)
	}
	if _, err := ParseRecipient(line); err != nil {
		t.Fatalf("ParseRecipient(inline) failed: %v", err)
	}
	emptyPub := filepath.Join(dir, "empty.pub")
	if err := os.WriteFile(emptyPub, []byte("# comment only\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseRecipient(emptyPub); err == nil {
		t.Fatal("expected error for pub file without keys")
	}
}

func TestYAMLBackup(t *testing.T) {
	files := map[string][]byte{
		"graph.yml":    []byte("# keep this comment\nversion: 2\nnodes: []\nedges: []\n"),
		"configs.json": validFiles()["configs.json"],
		"bundle.yaml":  []byte("host: example\nremotePath: /etc/bundle.txt\n"),
		"key.yml":      []byte("AUTH_TOKEN: '0123456789012345'\n"),
	}
	home := writeHome(t, files)
	if err := WriteSettings(filepath.Join(home, "backup.yaml"), Settings{Out: "~/backups"}); err != nil {
		t.Fatal(err)
	}
	settings, err := ReadSettings(filepath.Join(home, "backup.yaml"))
	if err != nil || settings.Out != "~/backups" {
		t.Fatal(settings, err)
	}
	collected, missing, err := Collect(home)
	if err != nil || len(missing) != 0 || len(collected) != len(files) {
		t.Fatal(Names(collected), missing, err)
	}
	private, _, line := sshKey(t, t.TempDir(), "test", "")
	r, _ := ParseRecipient(line)
	id, _ := LoadIdentity(private, nil)
	sealed, err := Seal(collected, time.Now(), r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Open(sealed, id)
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	changes, err := Plan(dest, got)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(dest, changes); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		data, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil || string(data) != string(want) {
			t.Errorf("failed to restore %s: %v", name, err)
		}
	}
	if _, err := Plan(dest, validFiles()); err == nil {
		t.Error("should not create a second key or graph in another format")
	}
	got["key.yaml"] = got["key.yml"]
	if _, err := Plan(t.TempDir(), got); err == nil {
		t.Error("accepted ambiguous backup")
	}
	delete(got, "key.yaml")
	got["key.yml"] = []byte("AUTH_TOKEN: short")
	if _, err := Plan(t.TempDir(), got); err == nil {
		t.Error("accepted invalid YAML key")
	}
}
