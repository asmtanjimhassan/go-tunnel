package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

const maxBody, maxSaved = 1 << 20, 20

type saved struct {
	req  *http.Request
	body []byte // nil with tooBig set: cannot replay
	big  bool
}

// inspector sits between the tunnel and the app, remembering requests in memory.
type inspector struct {
	addr, target string
	mu           sync.Mutex
	log          []saved
}

func newInspector(target string) (*inspector, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	in := &inspector{addr: l.Addr().String(), target: target}
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(&url.URL{Scheme: "http", Host: target})
		p.Out.Host = p.In.Host
	}}
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		head, _ := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		s := saved{req: r.Clone(context.Background()), body: head, big: len(head) > maxBody}
		if s.big {
			s.body = nil
		}
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(head), r.Body))
		in.mu.Lock()
		in.log = append(in.log, s)
		if len(in.log) > maxSaved {
			in.log = in.log[1:]
		}
		in.mu.Unlock()
		fmt.Printf("%s %q\n", r.Method, r.URL.Path)
		proxy.ServeHTTP(w, r)
	}))
	return in, nil
}

// replay sends saved request n (starting at 1) to the app again.
func (in *inspector) replay(n int) (string, error) {
	in.mu.Lock()
	if n < 1 || n > len(in.log) || in.log[n-1].big {
		in.mu.Unlock()
		return "", fmt.Errorf("cannot replay %d", n)
	}
	s := in.log[n-1]
	in.mu.Unlock()
	req := s.req.Clone(context.Background())
	req.URL.Scheme, req.URL.Host, req.RequestURI = "http", in.target, ""
	req.Body, req.ContentLength = io.NopCloser(bytes.NewReader(s.body)), int64(len(s.body))
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return "", err
	}
	res.Body.Close()
	return res.Status, nil
}

// console accepts "list" and "replay N".
func (in *inspector) console(r io.Reader, w io.Writer) {
	for s := bufio.NewScanner(r); s.Scan(); {
		f := strings.Fields(s.Text())
		switch {
		case len(f) == 1 && f[0] == "list":
			in.mu.Lock()
			for i, e := range in.log {
				fmt.Fprintf(w, "%d  %s %q\n", i+1, e.req.Method, e.req.URL.Path)
			}
			in.mu.Unlock()
		case len(f) == 2 && f[0] == "replay":
			n, _ := strconv.Atoi(f[1])
			status, err := in.replay(n)
			fmt.Fprintln(w, status, err)
		}
	}
}
