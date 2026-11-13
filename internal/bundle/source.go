package bundle

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// Source is the encrypted bundle text, read from a file. Watch keeps it in step with the file, so the server serves a
// new bundle as soon as it is written, without a restart.
type Source struct {
	path    string
	text    atomic.Pointer[string]
	lastErr string
}

// OpenSource reads the file once. The server has nothing to serve without it, so a missing or empty file is an error.
func OpenSource(path string) (*Source, error) {
	s := &Source{path: path}
	if _, err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// Text returns the bundle as it was last read.
func (s *Source) Text() string { return *s.text.Load() }

// Watch re-reads the file every interval until ctx is done. A file that cannot be read, or is empty, keeps the previous
// text, so a broken upload cannot take the service down. The error is logged once, not on every tick.
func (s *Source) Watch(ctx context.Context, interval time.Duration) {
	tick := time.Tick(interval)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
		}
		changed, err := s.reload()
		if err != nil {
			if s.lastErr != err.Error() {
				slog.Warn("bundle not reloaded, keeping the previous one", "path", s.path, "err", err)
				s.lastErr = err.Error()
			}
			continue
		}
		s.lastErr = ""
		if changed {
			slog.Info("bundle reloaded", "path", s.path, "bytes", len(s.Text()))
		}
	}
}

// reload reads the file and stores its text when it differs from the current one.
func (s *Source) reload() (changed bool, err error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return false, err
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return false, errors.New("file is empty")
	}
	if cur := s.text.Load(); cur != nil && *cur == text {
		return false, nil
	}
	s.text.Store(&text)
	return true, nil
}

// WriteText replaces path with text in one rename, so a reader never sees half of it. The text is encrypted, so the file
// is world-readable: the server runs as a dynamic user and must be able to read it.
func WriteText(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".bundle-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.WriteString(text); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Chmod(0o644); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
