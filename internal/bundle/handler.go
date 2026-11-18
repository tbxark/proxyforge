package bundle

import (
	"crypto/subtle"
	"io"
	"net/http"
	"sync/atomic"
)

// Handler serves GET /{auth}/{key}[?token={specific}], where auth is AUTH_TOKEN, key is a file path inside the bundle
// and token, when given, decrypts that file. The text is read from src on every request, so a reload is visible at
// once; the outer layer is cached until the bundle text changes (see unpacker). Unrecognized or unauthorized requests
// return 404 Not Found.
func Handler(src *Source) http.Handler {
	return HandlerWithRedirect(src, "")
}

// HandlerWithRedirect behaves like Handler, but redirects unrecognized or unauthorized requests to redirectURL when
// non-empty instead of returning 404 Not Found.
func HandlerWithRedirect(src *Source, redirectURL string) http.Handler {
	mux := http.NewServeMux()
	unpack := &unpacker{}
	denyFn := http.NotFound
	if redirectURL != "" {
		denyFn = func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, redirectURL, http.StatusFound)
		}
	}
	mux.HandleFunc("GET /{auth}/{key...}", func(w http.ResponseWriter, r *http.Request) {
		serveFile(w, r, src.Text(), unpack, denyFn)
	})
	// Without this, ServeMux would answer /{auth} with a 307 to /{auth}/ before the deny handler.
	mux.HandleFunc("/{auth}", denyFn)
	mux.HandleFunc("/", denyFn)
	return mux
}

// unpacker remembers the outer layer of the last bundle text that was opened with the right AUTH_TOKEN. Only a
// success is kept, so there is at most one entry and guessing tokens cannot grow it.
type unpacker struct {
	last     atomic.Pointer[unpacked]
	decrypts atomic.Int64 // how many times the outer layer was really decrypted
}

type unpacked struct {
	text, auth string
	entries    map[string]Entry
}

func (u *unpacker) entries(text, auth string) (map[string]Entry, error) {
	if c := u.last.Load(); c != nil && c.text == text && subtle.ConstantTimeCompare([]byte(c.auth), []byte(auth)) == 1 {
		return c.entries, nil
	}
	u.decrypts.Add(1)
	entries, err := Unpack(text, auth)
	if err != nil {
		return nil, err
	}
	u.last.Store(&unpacked{text: text, auth: auth, entries: entries})
	return entries, nil
}

func serveFile(w http.ResponseWriter, r *http.Request, encrypted string, unpack *unpacker, redirect http.HandlerFunc) {
	auth, key := r.PathValue("auth"), r.PathValue("key")
	if auth == "" || key == "" || encrypted == "" {
		redirect(w, r)
		return
	}
	entries, err := unpack.entries(encrypted, auth)
	if err != nil {
		redirect(w, r)
		return
	}
	entry, ok := entries[key]
	if !ok {
		redirect(w, r)
		return
	}
	token := r.URL.Query().Get("token")
	data := entry.Content
	if entry.Protected {
		if token == "" {
			redirect(w, r)
			return
		}
		if data, err = Decrypt(data, token); err != nil {
			redirect(w, r)
			return
		}
	} else if token != "" {
		redirect(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, data)
}
