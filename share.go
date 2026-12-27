package main

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"
)

//go:embed page.html
var pageHTML string

var page = template.Must(template.New("page").Parse(pageHTML))

type entry struct {
	Name, Link, Size, Date string
	Dir                    bool
}

type view struct {
	Login, Failed, Sub bool
	Path               string
	Entries            []entry
}

const session = 12 * time.Hour

// shareHandler serves a folder read-only. Browsers log in with a form;
// tools such as curl use basic auth. os.Root stops links escaping the folder.
func shareHandler(dir, password string) (http.Handler, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	files := http.FileServerFS(root.FS())
	var mu sync.Mutex
	sessions := map[string]time.Time{} // id -> expiry

	right := func(pass string) bool {
		ok := subtle.ConstantTimeCompare([]byte(pass), []byte(password)) == 1
		if !ok {
			time.Sleep(time.Second) // slows down guessing
		}
		return ok
	}
	render := func(w http.ResponseWriter, status int, v view) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		page.Execute(w, v)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if r.Method == http.MethodPost && r.URL.Path == "/_login" {
			if !right(r.PostFormValue("password")) {
				render(w, http.StatusUnauthorized, view{Login: true, Failed: true})
				return
			}
			id := rand.Text()
			mu.Lock()
			sessions[id] = time.Now().Add(session)
			mu.Unlock()
			http.SetCookie(w, &http.Cookie{Name: "session", Value: id, Path: "/",
				MaxAge: int(session.Seconds()), HttpOnly: true, SameSite: http.SameSiteStrictMode,
				Secure: strings.HasPrefix(r.Header.Get("Origin"), "https://")})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}

		cookie, _ := r.Cookie("session")
		logged := false
		if cookie != nil {
			mu.Lock()
			logged = time.Now().Before(sessions[cookie.Value])
			mu.Unlock()
		}
		if user, pass, ok := r.BasicAuth(); !logged && ok {
			logged = user == "guest" && right(pass)
		}
		if !logged {
			render(w, http.StatusUnauthorized, view{Login: true})
			return
		}

		if r.Method == http.MethodPost && r.URL.Path == "/_logout" {
			if cookie != nil {
				mu.Lock()
				delete(sessions, cookie.Value)
				mu.Unlock()
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		if strings.Contains(r.URL.Path, "/.") || strings.Contains(r.URL.Path, `\`) {
			http.NotFound(w, r)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "."
		}
		info, err := fs.Stat(root.FS(), name)
		if err != nil || !info.IsDir() || !strings.HasSuffix(r.URL.Path, "/") {
			files.ServeHTTP(w, r) // files (resumable), redirects and errors
			return
		}
		list, err := fs.ReadDir(root.FS(), name)
		if err != nil {
			http.Error(w, "cannot read folder", http.StatusInternalServerError)
			return
		}
		v := view{Path: r.URL.Path, Sub: name != "."}
		for _, d := range list {
			i, err := d.Info()
			if err != nil || strings.HasPrefix(d.Name(), ".") {
				continue
			}
			e := entry{Name: d.Name(), Dir: d.IsDir(), Date: i.ModTime().Format("2 Jan 2006")}
			link := url.URL{Path: d.Name()}
			if e.Dir {
				link.Path += "/"
			} else {
				e.Size = size(i.Size())
			}
			e.Link = link.String()
			v.Entries = append(v.Entries, e)
		}
		render(w, http.StatusOK, v)
	}), nil
}

func size(n int64) string {
	f, units := float64(n), []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f, i = f/1024, i+1
	}
	return fmt.Sprintf("%.*f %s", min(i, 1), f, units[i])
}
