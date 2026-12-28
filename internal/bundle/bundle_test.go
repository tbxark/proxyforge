package bundle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	text := "hello 世界\n{\"a\":1}"
	enc, err := Encrypt(text, "secret-token-1234")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decrypt(enc, "secret-token-1234")
	if err != nil {
		t.Fatal(err)
	}
	if got != text {
		t.Fatalf("got %q, want %q", got, text)
	}
	if _, err := Decrypt(enc, "wrong-token-12345"); err == nil {
		t.Fatal("decrypting with the wrong password succeeded")
	}
	if _, err := Encrypt(text, ""); err == nil {
		t.Fatal("empty token must be rejected by Encrypt")
	}
}

func TestPackEncryptsEachFolderWithItsOwnToken(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"server/us/sing-box":  "server config",
		"client/surge/a.conf": "client config",
		"root.txt":            "plain at the top",
		".DS_Store":           "junk",
	})
	key, created, err := LoadOrCreateKey(filepath.Join(t.TempDir(), "key.json"), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("a missing key file should be created")
	}

	text, files, err := Pack(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("packed %v, want 3 files (.DS_Store is skipped)", files)
	}
	entries, err := Unpack(text, key.AuthToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := entries[".DS_Store"]; ok {
		t.Error(".DS_Store was packed")
	}
	if entries["root.txt"].Protected || entries["root.txt"].Content != "plain at the top" {
		t.Errorf("root file should stay plain inside the outer layer, got %+v", entries["root.txt"])
	}
	for name, token := range map[string]string{"server/us/sing-box": key.SpecificToken["server/"], "client/surge/a.conf": key.SpecificToken["client/"]} {
		if !entries[name].Protected {
			t.Errorf("%s should be marked protected", name)
		}
		got, err := Decrypt(entries[name].Content, token)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got == "" {
			t.Errorf("%s decrypted to nothing", name)
		}
	}
}

func TestLoadOrCreateKeyReusesTheFileAndMatchesFolders(t *testing.T) {
	dir := writeTree(t, map[string]string{"server/us/x": "a", "client/y": "b", "configs/z": "c"})
	path := filepath.Join(t.TempDir(), "key.json")

	first, created, err := LoadOrCreateKey(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("first call should create the key")
	}
	for _, folder := range []string{"server/", "client/", "configs/"} {
		if first.SpecificToken[folder] == "" {
			t.Errorf("no token generated for %s", folder)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("key mode %v, want 0600", info.Mode().Perm())
	}

	second, created, err := LoadOrCreateKey(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	if created || second.AuthToken != first.AuthToken || second.SpecificToken["server/"] != first.SpecificToken["server/"] {
		t.Fatal("second call should load the same key")
	}
}

func TestMissingTokensListsFoldersWithoutAToken(t *testing.T) {
	dir := writeTree(t, map[string]string{"server/a": "a", "pve/b": "b"})
	key := Key{AuthToken: "auth-0123456789abcdef", SpecificToken: map[string]string{"server/": "spec-0123456789abcdef"}}
	missing, err := MissingTokens(key, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "pve" {
		t.Fatalf("missing %v, want [pve]", missing)
	}
}

func TestKeyRejectsShortTokens(t *testing.T) {
	dir := writeTree(t, map[string]string{"a.txt": "plain"})
	if _, err := ParseKey([]byte(`{"AUTH_TOKEN":"short"}`)); err == nil {
		t.Error("ParseKey accepted short AUTH_TOKEN")
	}
	if _, err := ParseKey([]byte(`{"AUTH_TOKEN":"auth-0123456789abcdef","SPECIFIC_TOKEN":{"server/":"short"}}`)); err == nil {
		t.Error("ParseKey accepted short SPECIFIC_TOKEN")
	}
	if _, _, err := Pack(dir, Key{AuthToken: "short"}); err == nil {
		t.Error("Pack accepted short AUTH_TOKEN")
	}
}

func TestHandlerServesFilesAndRejectsUnauthorized(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"server/us/sing-box": "server config",
		"server/us/empty":    "",
		"root.txt":           "plain",
		"empty.txt":          "",
	})
	key, _, err := LoadOrCreateKey(filepath.Join(t.TempDir(), "key.json"), dir)
	if err != nil {
		t.Fatal(err)
	}
	text, _, err := Pack(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(openText(t, text))
	specific := key.SpecificToken["server/"]

	cases := []struct {
		name, method, target string
		wantStatus           int
		wantBody             string
	}{
		{"plain file", http.MethodGet, "/" + key.AuthToken + "/root.txt", http.StatusOK, "plain"},
		{"empty plain file", http.MethodGet, "/" + key.AuthToken + "/empty.txt", http.StatusOK, ""},
		{"plain file with unexpected token", http.MethodGet, "/" + key.AuthToken + "/root.txt?token=nope", http.StatusNotFound, ""},
		{"nested file with token", http.MethodGet, "/" + key.AuthToken + "/server/us/sing-box?token=" + specific, http.StatusOK, "server config"},
		{"empty nested file with token", http.MethodGet, "/" + key.AuthToken + "/server/us/empty?token=" + specific, http.StatusOK, ""},
		{"protected file without token", http.MethodGet, "/" + key.AuthToken + "/server/us/sing-box", http.StatusNotFound, ""},
		{"wrong specific token", http.MethodGet, "/" + key.AuthToken + "/server/us/sing-box?token=nope", http.StatusNotFound, ""},
		{"wrong auth token", http.MethodGet, "/nope/root.txt", http.StatusNotFound, ""},
		{"unknown file", http.MethodGet, "/" + key.AuthToken + "/missing", http.StatusNotFound, ""},
		{"no key", http.MethodGet, "/" + key.AuthToken, http.StatusNotFound, ""},
		{"not GET", http.MethodPost, "/" + key.AuthToken + "/root.txt", http.StatusNotFound, ""},
		{"root", http.MethodGet, "/", http.StatusNotFound, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, nil))
			if rec.Code != tc.wantStatus {
				t.Fatalf("status %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus != http.StatusOK {
				return
			}
			if rec.Body.String() != tc.wantBody {
				t.Errorf("body %q, want %q", rec.Body.String(), tc.wantBody)
			}
		})
	}
}

// openText puts text in a file and opens it as a Source, the way bundle-server does.
func openText(t *testing.T, text string) *Source {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bundle.txt")
	if err := WriteText(path, text); err != nil {
		t.Fatal(err)
	}
	src, err := OpenSource(path)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestSourceReloadsWhenTheFileChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bundle.txt")
	if err := WriteText(path, "first"); err != nil {
		t.Fatal(err)
	}
	src, err := OpenSource(path)
	if err != nil {
		t.Fatal(err)
	}
	if src.Text() != "first" {
		t.Fatalf("text %q, want first", src.Text())
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go src.Watch(ctx, 5*time.Millisecond)

	if err := WriteText(path, "second"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for src.Text() != "second" {
		if time.Now().After(deadline) {
			t.Fatalf("text still %q after the file changed", src.Text())
		}
		time.Sleep(5 * time.Millisecond)
	}

	// A broken upload (empty file) must keep the last good text.
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if src.Text() != "second" {
		t.Fatalf("empty file replaced the bundle: %q", src.Text())
	}
}

func TestOpenSourceRejectsMissingOrEmptyFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := OpenSource(filepath.Join(dir, "missing.txt")); err == nil {
		t.Error("missing file accepted")
	}
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, []byte("\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSource(empty); err == nil {
		t.Error("empty file accepted")
	}
}

func TestLinksAddTheSpecificTokenAndEscapeThePath(t *testing.T) {
	key := Key{AuthToken: "auth", SpecificToken: map[string]string{"server/": "s3cr3t"}}
	links := Links("https://nodes.example/", key, []string{"client/a.conf", "server/us/sing box", "root.txt"})
	want := []string{
		"https://nodes.example/auth/client/a.conf",
		"https://nodes.example/auth/server/us/sing%20box?token=s3cr3t",
		"https://nodes.example/auth/root.txt",
	}
	for i, link := range links {
		if link.URL != want[i] {
			t.Errorf("link %d = %s, want %s", i, link.URL, want[i])
		}
	}
}

func TestUnpackerDecryptsTheOuterLayerOncePerBundle(t *testing.T) {
	key := Key{AuthToken: "auth-0123456789abcdef"}
	pack := func(content string) string {
		dir := writeTree(t, map[string]string{"a.txt": content})
		text, _, err := Pack(dir, key)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	first, second := pack("one"), pack("two")
	u := &unpacker{}
	for range 3 {
		entries, err := u.entries(first, key.AuthToken)
		if err != nil || entries["a.txt"].Content != "one" {
			t.Fatalf("entries = %v, %v", entries, err)
		}
	}
	if n := u.decrypts.Load(); n != 1 {
		t.Errorf("decrypted %d times for one bundle, want 1", n)
	}
	if _, err := u.entries(first, "wrong-0123456789abcdef"); err == nil {
		t.Error("a wrong token must not be served from the cache")
	}
	if entries, err := u.entries(second, key.AuthToken); err != nil || entries["a.txt"].Content != "two" {
		t.Errorf("a new bundle text must be opened again: %v, %v", entries, err)
	}
}

func TestSettingsRoundTripAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bundle.json")
	if got, err := ReadSettings(path); err != nil || !reflect.DeepEqual(got, Settings{}) {
		t.Fatalf("a missing file is empty settings: %+v, %v", got, err)
	}
	want := Settings{Host: "nodes", URL: "https://nodes.example.com", RemotePath: "/srv/bundle.txt",
		AfterUpdate: []string{"surge-cli external-resource update abc", "echo done"}}
	if err := WriteSettings(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadSettings(path); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("read %+v, %v", got, err)
	}
	for name, bad := range map[string]Settings{
		"option-like host":   {Host: "-oProxyCommand=x"},
		"relative path":      {RemotePath: "bundle.txt"},
		"directory path":     {RemotePath: "/etc/proxygen/"},
		"newline in path":    {RemotePath: "/etc/a\nb"},
		"url without scheme": {URL: "nodes.example.com"},
		"blank hook":         {AfterUpdate: []string{"echo a", "  "}},
	} {
		if bad.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if (Settings{}).Remote() != DefaultRemotePath {
		t.Error("the default remote path")
	}
}

func TestBuildPacksTheFolderWithTheKeysOfKeyJson(t *testing.T) {
	dir := writeTree(t, map[string]string{"server/us/config.json": "cfg", "client/a.txt": "sub"})
	keyPath := filepath.Join(t.TempDir(), "key.json")
	out := filepath.Join(t.TempDir(), "bundle.txt")
	built, err := Build(dir, keyPath, out)
	if err != nil || !built.KeyCreated || len(built.Files) != 2 || len(built.Missing) != 0 {
		t.Fatalf("built %+v, %v", built, err)
	}
	text, _ := os.ReadFile(out)
	entries, err := Unpack(string(text), built.Key.AuthToken)
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries %v, %v", entries, err)
	}
	again, err := Build(dir, keyPath, out)
	if err != nil || again.KeyCreated || again.Key.AuthToken != built.Key.AuthToken {
		t.Fatalf("the second run must reuse key.json: %+v, %v", again, err)
	}
	text2, _ := os.ReadFile(out)
	if built.Text != string(text) || again.Text != string(text2) {
		t.Fatalf("Built.Text mismatch: len=%d/%d", len(built.Text), len(again.Text))
	}
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(keyData), "\n") || strings.HasSuffix(string(keyData), "\n\n") {
		t.Fatalf("key.json must end with a single newline, got %q", keyData)
	}
}

func TestFilesSkipsHiddenEntries(t *testing.T) {
	dir := writeTree(t, map[string]string{
		".DS_Store":        "junk",
		".env":             "SECRET=1",
		".git/config":      "[core]",
		"sub/.hidden":      "hidden",
		"server/a/ok.json": "{}",
	})
	got, err := Files(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"server/a/ok.json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Files = %v, want %v", got, want)
	}
}

func TestSpecificForSkipsEmptyTokens(t *testing.T) {
	key := Key{
		AuthToken: "auth-0123456789abcdef",
		SpecificToken: map[string]string{
			"server/":        "spec-0123456789abcdef",
			"server/us/":     "",
			"client/":        "",
			"":               "ignored-0123456789abcdef",
		},
	}
	if tok, ok := key.specificFor("server/us/a.json"); !ok || tok != "spec-0123456789abcdef" {
		t.Fatalf("specificFor(server/us/a.json) = %q, %v; want spec-0123456789abcdef, true", tok, ok)
	}
	if tok, ok := key.specificFor("client/a.yaml"); ok || tok != "" {
		t.Fatalf("specificFor(client/a.yaml) = %q, %v; want empty, false", tok, ok)
	}
	dir := writeTree(t, map[string]string{"server/x": "1", "client/x": "2"})
	missing, err := MissingTokens(key, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(missing, []string{"client"}) {
		t.Fatalf("MissingTokens = %v, want [client]", missing)
	}
}

func TestWatchNonPositiveIntervalStopsOnCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bundle.txt")
	if err := os.WriteFile(path, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	src, err := OpenSource(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		src.Watch(ctx, 0)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Watch did not return after context cancellation")
	}
}

func TestHandlerWithRedirect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bundle.txt")
	if err := os.WriteFile(path, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	src, err := OpenSource(path)
	if err != nil {
		t.Fatal(err)
	}
	h := HandlerWithRedirect(src, "https://example.com/nope")
	req := httptest.NewRequest(http.MethodGet, "/unknown", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://example.com/nope" {
		t.Fatalf("got %d location=%q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestYAMLSettingsAndKey(t *testing.T) {
	dir := writeTree(t, map[string]string{"server/a.txt": "hello"})
	settings := Settings{Host: "example", RemotePath: "/etc/bundle.txt", AfterUpdate: []string{"echo hello"}}
	path := filepath.Join(dir, "bundle.yml")
	if err := WriteSettings(path, settings); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadSettings(path); err != nil || !reflect.DeepEqual(got, settings) {
		t.Fatal(got, err)
	}
	if err := os.WriteFile(path, []byte("host: -bad\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSettings(path); err == nil {
		t.Fatal("accepted unsafe host")
	}
	keyPath := filepath.Join(dir, "key.yaml")
	key, created, err := LoadOrCreateKey(keyPath, dir)
	if err != nil || !created || key.SpecificToken["server/"] == "" {
		t.Fatal("new key", created, err)
	}
	if got, created, err := LoadOrCreateKey(keyPath, dir); err != nil || created || !reflect.DeepEqual(got, key) {
		t.Fatal("existing key", created, err)
	}
	info, err := os.Stat(keyPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("expected private key file", err)
	}
}
