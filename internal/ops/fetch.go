package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/tbxark/proxy/internal/core"
)

// FetchMode says where a link's content comes from.
type FetchMode int

const (
	// FetchAuto uses what was fetched before, and goes to the network for what was not.
	FetchAuto FetchMode = iota
	// FetchRefresh always goes to the network, and keeps the answer.
	FetchRefresh
	// FetchOffline never goes to the network.
	FetchOffline
)

const maxFetchBody = 32 << 20

// Fetcher gets subscription links, keeping the answers in a directory so a preview does not hit the network on every edit.
type Fetcher struct {
	// Dir is where answers are kept (created owner-only); empty keeps nothing.
	Dir string
	// Client is the HTTP client; nil is one with a 30 second timeout.
	Client *http.Client
}

func (f *Fetcher) client() *http.Client {
	if f.Client != nil {
		return f.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (f *Fetcher) cachePath(link string) string {
	sum := sha256.Sum256([]byte(link))
	return filepath.Join(f.Dir, hex.EncodeToString(sum[:8])+".body")
}

// Fetch gets each URL once. A link that cannot be had is reported in its entry, not as an error of the whole.
func (f *Fetcher) Fetch(ctx context.Context, urls []string, mode FetchMode) map[string]core.Fetched {
	out := map[string]core.Fetched{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, link := range slices.Compact(slices.Sorted(slices.Values(urls))) {
		wg.Go(func() {
			result := f.fetchOne(ctx, link, mode)
			mu.Lock()
			out[link] = result
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

func (f *Fetcher) fetchOne(ctx context.Context, link string, mode FetchMode) core.Fetched {
	if mode != FetchRefresh && f.Dir != "" {
		switch body, err := os.ReadFile(f.cachePath(link)); {
		case err == nil:
			return core.Fetched{URL: link, Body: body, Source: "cache"}
		case !errors.Is(err, fs.ErrNotExist):
			return core.Fetched{URL: link, Error: err.Error()}
		}
	}
	if mode == FetchOffline {
		return core.Fetched{URL: link, Error: "not fetched yet, and offline"}
	}
	body, err := f.get(ctx, link)
	if err != nil {
		return core.Fetched{URL: link, Error: err.Error()}
	}
	if f.Dir != "" {
		if err := writeCache(f.cachePath(link), body); err != nil {
			return core.Fetched{URL: link, Error: "keeping the answer: " + err.Error()}
		}
	}
	return core.Fetched{URL: link, Body: body, Source: "network"}
}

func (f *Fetcher) get(ctx context.Context, link string) ([]byte, error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%q is not an http(s) address", link)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	res, err := f.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxFetchBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxFetchBody {
		return nil, fmt.Errorf("the answer is larger than %d MB", maxFetchBody>>20)
	}
	return body, nil
}

// writeCache replaces the file atomically; links can carry credentials in their answers, so owner-only.
func writeCache(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".fetch-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(body); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
