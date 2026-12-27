package main

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

var logFile = "downloads.log"

type counter struct {
	http.ResponseWriter
	n      int64
	status int
}

func (c *counter) WriteHeader(s int) { c.status = s; c.ResponseWriter.WriteHeader(s) }
func (c *counter) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	c.n += int64(n)
	return n, err
}

// record notes who fetched what. The address header is only as honest as the proxy.
func record(r *http.Request, name, via string, sent int64, complete bool) {
	who := r.Header.Get("Cf-Connecting-Ip")
	if who == "" {
		who = r.RemoteAddr
	}
	state := "INCOMPLETE"
	if complete {
		state = "complete"
	}
	line := fmt.Sprintf("%s %q %s %d bytes range=%q by=%q via=%s device=%q",
		time.Now().Format(time.RFC3339), name, state, sent, r.Header.Get("Range"), who, via, r.UserAgent())
	log.Print(line)
	if f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintln(f, line)
		f.Close()
	}
}

func serveFile(w http.ResponseWriter, r *http.Request, root *os.Root, name, via string) {
	f, err := root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	c := &counter{ResponseWriter: w, status: http.StatusOK}
	http.ServeContent(c, r, info.Name(), info.ModTime(), f)
	if r.Method == http.MethodGet && c.status < 300 {
		record(r, name, via, c.n, strconv.FormatInt(c.n, 10) == w.Header().Get("Content-Length"))
	}
}

// serveZip streams a folder as a ZIP without building it on disk.
func serveZip(w http.ResponseWriter, r *http.Request, root *os.Root, dir string) {
	if info, err := root.Stat(dir); err != nil || !info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="folder.zip"`)
	c := &counter{ResponseWriter: w}
	z := zip.NewWriter(c)
	err := fs.WalkDir(root.FS(), dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != dir && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h := &zip.FileHeader{Name: strings.TrimPrefix(name, dir+"/"), Method: zip.Deflate, Modified: info.ModTime()}
		switch strings.ToLower(path.Ext(name)) {
		case ".gz", ".zip", ".jpg", ".jpeg", ".png", ".mp4", ".bam":
			h.Method = zip.Store // already compressed
		}
		out, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		in, err := root.Open(name)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(out, in)
		return err
	})
	if err == nil {
		err = z.Close()
	}
	record(r, dir+" (zip)", "password", c.n, err == nil)
	if err != nil {
		panic(http.ErrAbortHandler) // so a broken ZIP is not reported as finished
	}
}

// hasher computes SHA-256 sums one at a time in the background.
type hasher struct {
	mu   sync.Mutex
	sums map[string]string
	jobs chan [2]string // name, cache key
}

func newHasher(root *os.Root) *hasher {
	h := &hasher{sums: map[string]string{}, jobs: make(chan [2]string, 1000)}
	go func() {
		for j := range h.jobs {
			sum := ""
			if f, err := root.Open(j[0]); err == nil {
				s := sha256.New()
				if _, err := io.Copy(s, f); err == nil {
					sum = fmt.Sprintf("%x", s.Sum(nil))
				}
				f.Close()
			}
			h.mu.Lock()
			h.sums[j[1]] = sum
			h.mu.Unlock()
		}
	}()
	return h
}

// get returns the sum if it is ready, and otherwise queues the file.
func (h *hasher) get(name string, info fs.FileInfo) string {
	key := fmt.Sprint(name, info.Size(), info.ModTime().UnixNano())
	h.mu.Lock()
	defer h.mu.Unlock()
	sum, known := h.sums[key]
	if !known {
		select {
		case h.jobs <- [2]string{name, key}:
			h.sums[key] = ""
		default:
		}
	}
	return sum
}
