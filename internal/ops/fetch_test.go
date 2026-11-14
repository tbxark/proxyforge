package ops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFetcherKeepsAnswersAndHonoursTheMode(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/down":
			http.Error(w, "no", http.StatusServiceUnavailable)
		default:
			_, _ = w.Write([]byte("body of " + r.URL.Path))
		}
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "cache")
	f := &Fetcher{Dir: dir}
	ctx := context.Background()
	a, b, down := srv.URL+"/a", srv.URL+"/b", srv.URL+"/down"

	// Offline with nothing kept: reported on the entry, no request made.
	if got := f.Fetch(ctx, []string{a}, FetchOffline)[a]; got.Error == "" || hits.Load() != 0 {
		t.Fatalf("offline: %+v, %d requests", got, hits.Load())
	}
	// Auto goes to the network once, then serves from the cache.
	got := f.Fetch(ctx, []string{a, b, a}, FetchAuto)
	if string(got[a].Body) != "body of /a" || got[a].Source != "network" || string(got[b].Body) != "body of /b" || hits.Load() != 2 {
		t.Fatalf("first: %+v, %d requests", got, hits.Load())
	}
	if got = f.Fetch(ctx, []string{a}, FetchAuto); got[a].Source != "cache" || hits.Load() != 2 {
		t.Fatalf("second: %+v, %d requests", got[a], hits.Load())
	}
	if got = f.Fetch(ctx, []string{a}, FetchOffline); string(got[a].Body) != "body of /a" || got[a].Source != "cache" {
		t.Fatalf("offline with a cache: %+v", got[a])
	}
	// Refresh goes to the network again.
	if got = f.Fetch(ctx, []string{a}, FetchRefresh); got[a].Source != "network" || hits.Load() != 3 {
		t.Fatalf("refresh: %+v, %d requests", got[a], hits.Load())
	}
	// A failure is the entry's error, and it does not replace what was kept.
	if got = f.Fetch(ctx, []string{down}, FetchRefresh); !strings.Contains(got[down].Error, "HTTP 503") {
		t.Fatalf("down: %+v", got[down])
	}
	// Owner-only, since the answers can hold credentials.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("%d cache files", len(entries))
	}
	if info, _ := entries[0].Info(); info.Mode().Perm() != 0o600 {
		t.Errorf("cache file mode %v", info.Mode().Perm())
	}
}

func TestFetcherRefusesAddressesThatAreNotHTTP(t *testing.T) {
	f := &Fetcher{}
	for _, link := range []string{"file:///etc/passwd", "ftp://example.com/x", "not a url", "http://"} {
		if got := f.Fetch(context.Background(), []string{link}, FetchRefresh)[link]; !strings.Contains(got.Error, "not an http(s) address") {
			t.Errorf("%q: %+v", link, got)
		}
	}
}

func TestFetcherStillReturnsAnAnswerItCouldNotKeep(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("fresh")) }))
	defer srv.Close()
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f := &Fetcher{Dir: filepath.Join(blocker, "cache")} // a directory cannot be made inside a file
	got := f.Fetch(context.Background(), []string{srv.URL}, FetchAuto)[srv.URL]
	if got.Error != "" || string(got.Body) != "fresh" || got.Source != "network" {
		t.Errorf("a cache that cannot be written must not lose the answer: %+v", got)
	}
}
