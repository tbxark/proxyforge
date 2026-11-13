package bundle

import (
	"io"
	"net/http"
)

// DefaultRedirect is where every request the bundle cannot answer is sent, as the worker does.
const DefaultRedirect = "https://tbxark.com/"

// Handler serves GET /{auth}/{key}[?token={specific}], where auth is AUTH_TOKEN, key is a file path inside the bundle
// and token, when given, decrypts that file. The bundle is decrypted on every request, like the worker does, and the
// text is read from src each time, so a reload is visible at once. Anything else, including a wrong token, redirects to
// DefaultRedirect.
func Handler(src *Source) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{auth}/{key...}", func(w http.ResponseWriter, r *http.Request) {
		serveFile(w, r, src.Text())
	})
	// Without this, ServeMux would answer /{auth} with a 307 to /{auth}/ before the redirect.
	mux.HandleFunc("/{auth}", redirect)
	mux.HandleFunc("/", redirect)
	return mux
}

func serveFile(w http.ResponseWriter, r *http.Request, encrypted string) {
	auth, key := r.PathValue("auth"), r.PathValue("key")
	if auth == "" || key == "" || encrypted == "" {
		redirect(w, r)
		return
	}
	entries, err := Unpack(encrypted, auth)
	if err != nil {
		redirect(w, r)
		return
	}
	data := entries[key]
	if token := r.URL.Query().Get("token"); token != "" && data != "" {
		if data, err = Decrypt(data, token); err != nil {
			redirect(w, r)
			return
		}
	}
	if data == "" {
		redirect(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, data)
}

func redirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, DefaultRedirect, http.StatusFound)
}
