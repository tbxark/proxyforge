package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestRunRejectsNonPositiveReload(t *testing.T) {
	bundlePath := filepath.Join(t.TempDir(), "bundle.txt")
	if err := os.WriteFile(bundlePath, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, reload := range []string{"0s", "-1s"} {
		var stderr bytes.Buffer
		err := runWith(context.Background(), []string{"-configs", bundlePath, "-reload", reload}, &stderr)
		if err == nil || !strings.Contains(err.Error(), "-reload") {
			t.Fatalf("reload=%s: got err=%v", reload, err)
		}
	}
}

func TestRunServesWithCustomRedirectAndShutsDownOnCancel(t *testing.T) {
	bundlePath := filepath.Join(t.TempDir(), "bundle.txt")
	if err := os.WriteFile(bundlePath, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = w.Close()
		_ = r.Close()
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- runWith(ctx, []string{
			"-addr", "127.0.0.1:0",
			"-configs", bundlePath,
			"-reload", "10ms",
			"-redirect", "https://example.com/",
		}, w)
	}()

	urlCh := make(chan string, 1)
	urlRe := regexp.MustCompile(`http://127\.0\.0\.1:\d+`)
	go func() {
		br := bufio.NewReader(r)
		for {
			line, err := br.ReadString('\n')
			if m := urlRe.FindString(line); m != "" {
				urlCh <- m
				_, _ = io.Copy(io.Discard, br)
				return
			}
			if err != nil {
				return
			}
		}
	}()

	var baseURL string
	select {
	case baseURL = <-urlCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for bundle-server listen URL")
	}

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get(baseURL + "/unknown")
	if err != nil {
		t.Fatalf("GET /unknown failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "https://example.com/" {
		t.Fatalf("redirect response = %d Location=%q, want 302 https://example.com/", resp.StatusCode, resp.Header.Get("Location"))
	}

	cancel()
	select {
	case err := <-errCh:
		_ = w.Close()
		if err != nil {
			t.Fatalf("runWith returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runWith did not shut down promptly")
	}
}

func TestRunReturns404ByDefaultWithoutRedirect(t *testing.T) {
	bundlePath := filepath.Join(t.TempDir(), "bundle.txt")
	if err := os.WriteFile(bundlePath, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = w.Close()
		_ = r.Close()
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- runWith(ctx, []string{"-addr", "127.0.0.1:0", "-configs", bundlePath}, w)
	}()

	urlCh := make(chan string, 1)
	urlRe := regexp.MustCompile(`http://127\.0\.0\.1:\d+`)
	go func() {
		br := bufio.NewReader(r)
		for {
			line, err := br.ReadString('\n')
			if m := urlRe.FindString(line); m != "" {
				urlCh <- m
				_, _ = io.Copy(io.Discard, br)
				return
			}
			if err != nil {
				return
			}
		}
	}()

	var baseURL string
	select {
	case baseURL = <-urlCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for bundle-server listen URL")
	}

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get(baseURL + "/unknown")
	if err != nil {
		t.Fatalf("GET /unknown failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("default response = %d, want 404", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-errCh:
		_ = w.Close()
		if err != nil {
			t.Fatalf("runWith returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runWith did not shut down promptly")
	}
}
