package main

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strings"
	"time"
)

// shareHandler serves a folder read-only behind a password.
// os.Root stops links from escaping the folder.
func shareHandler(dir, password string) (http.Handler, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	files := http.FileServerFS(root.FS())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		if user != "guest" || subtle.ConstantTimeCompare([]byte(pass), []byte(password)) != 1 {
			time.Sleep(time.Second) // slows down guessing
			w.Header().Set("WWW-Authenticate", `Basic realm="files"`)
			http.Error(w, "password required", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		if strings.Contains(r.URL.Path, "/.") || strings.Contains(r.URL.Path, `\.`) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	}), nil
}
