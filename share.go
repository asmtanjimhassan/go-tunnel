package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed page.html
var pageHTML string

var page = template.Must(template.New("page").Parse(pageHTML))

type entry struct {
	Name, Link, Size, Date, Path, Sum string
	Dir                               bool
}

type view struct {
	Login, Failed, Sub bool
	Path, Dir, Shared  string
	Entries            []entry
}

const session = 12 * time.Hour

// shareHandler serves a folder read-only. Browsers log in with a form;
// tools such as curl use basic auth. os.Root stops links escaping the folder.
func shareHandler(dir, password string) (http.Handler, io.Closer, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	sums := newHasher(root)
	key := []byte(rand.Text()) // new on every start, so restarting revokes links
	sign := func(name, expiry string) string {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(name + "\n" + expiry))
		return hex.EncodeToString(m.Sum(nil))
	}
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

		if name, ok := strings.CutPrefix(r.URL.Path, "/_s/"); ok {
			e, sig := r.URL.Query().Get("e"), r.URL.Query().Get("s")
			until, _ := strconv.ParseInt(e, 10, 64)
			if !visible(name) || !hmac.Equal([]byte(sig), []byte(sign(name, e))) || time.Now().Unix() > until {
				http.Error(w, "this link is invalid or has expired", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Disposition", "attachment")
			serveFile(w, r, root, name, "link")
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
		if r.Method == http.MethodPost && r.URL.Path == "/_share" {
			name := r.PostFormValue("file")
			hours, _ := strconv.Atoi(r.PostFormValue("hours"))
			if !visible(name) || hours < 1 || hours > 168 {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			e := strconv.FormatInt(time.Now().Add(time.Duration(hours)*time.Hour).Unix(), 10)
			u := url.URL{Path: "/_s/" + name, RawQuery: url.Values{"e": {e}, "s": {sign(name, e)}}.Encode()}
			render(w, http.StatusOK, view{Shared: u.String()})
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

		if r.URL.Path == "/_zip" {
			d := r.URL.Query().Get("d")
			if d != "." && !visible(d) {
				http.NotFound(w, r)
				return
			}
			serveZip(w, r, root, d)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "."
		}
		info, err := root.Stat(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if !info.IsDir() {
			serveFile(w, r, root, name, "password")
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/") {
			u := url.URL{Path: "/" + name + "/"}
			http.Redirect(w, r, u.String(), http.StatusSeeOther)
			return
		}
		list, err := fs.ReadDir(root.FS(), name)
		if err != nil {
			http.Error(w, "cannot read folder", http.StatusInternalServerError)
			return
		}
		v := view{Path: r.URL.Path, Dir: name, Sub: name != "."}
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
				e.Path = path.Join(name, d.Name())
				if i.Mode().IsRegular() {
					e.Sum = sums.get(e.Path, i)
				}
			}
			e.Link = link.String()
			v.Entries = append(v.Entries, e)
		}
		render(w, http.StatusOK, v)
	}), root, nil
}

// visible reports whether name is a clean relative path with no hidden parts.
func visible(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.HasPrefix(name, ".") &&
		!strings.Contains(name, "/.") && !strings.Contains(name, `\`)
}

func size(n int64) string {
	f, units := float64(n), []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f, i = f/1024, i+1
	}
	return fmt.Sprintf("%.*f %s", min(i, 1), f, units[i])
}
