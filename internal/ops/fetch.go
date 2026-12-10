package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/tbxark/proxyforge/internal/atomicfile"
	"github.com/tbxark/proxyforge/internal/configs"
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
func (f *Fetcher) Fetch(ctx context.Context, urls []string, mode FetchMode) map[string]configs.Fetched {
	out := map[string]configs.Fetched{}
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

func (f *Fetcher) fetchOne(ctx context.Context, link string, mode FetchMode) configs.Fetched {
	if mode != FetchRefresh && f.Dir != "" {
		body, err := os.ReadFile(f.cachePath(link))
		switch {
		case err == nil:
			return configs.Fetched{URL: link, Body: body, Source: "cache"}
		case !errors.Is(err, fs.ErrNotExist) && mode == FetchOffline:
			return configs.Fetched{URL: link, Error: "reading what was kept: " + err.Error()}
		}
		// Anything else that goes wrong with the cache only means there is nothing kept: go to the network.
	}
	if mode == FetchOffline {
		return configs.Fetched{URL: link, Error: "not fetched yet, and offline"}
	}
	body, err := f.get(ctx, link)
	if err != nil {
		return configs.Fetched{URL: link, Error: err.Error()}
	}
	// Links can carry credentials in their answers, so the cache is owner-only. Failing to keep an answer does not make
	// it any less good: it is used this time, and the next preview just fetches it again.
	if f.Dir != "" {
		if err := atomicfile.Write(f.cachePath(link), body, 0o600); err != nil {
			slog.Warn("could not keep a fetched subscription", "url", link, "err", err)
		}
	}
	return configs.Fetched{URL: link, Body: body, Source: "network"}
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
