package main

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestShareThroughTunnel(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/notes.txt", []byte("hello"), 0o600)
	os.WriteFile(dir+"/.env", []byte("secret"), 0o600)
	h, err := shareHandler(dir, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	app := httptest.NewServer(h)
	defer app.Close()
	in, err := newInspector(app.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	const token = "test-token-123"
	r := newRelay(listen("127.0.0.1:0", nil), listen("127.0.0.1:0", nil), token)
	control, public := r.control.Addr().String(), r.public.Addr().String()
	go (&client{server: control, local: in.addr, token: token}).run()

	web := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	get := func(path, pass string) (int, string) {
		req, _ := http.NewRequest("GET", "http://"+public+path, nil)
		req.SetBasicAuth("guest", pass)
		for range 100 {
			if res, err := web.Do(req); err == nil {
				defer res.Body.Close()
				body, _ := io.ReadAll(res.Body)
				return res.StatusCode, string(body)
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("no response")
		return 0, ""
	}
	expect := func(path, pass string, want int) {
		t.Helper()
		if code, _ := get(path, pass); code != want {
			t.Fatalf("%s: got %d, want %d", path, code, want)
		}
	}

	if _, body := get("/notes.txt", "test-password"); body != "hello" {
		t.Fatalf("got %q", body)
	}
	expect("/notes.txt", "wrong", 401)
	expect("/.env", "test-password", 404)
	if status, err := in.replay(1); err != nil || status != "200 OK" {
		t.Fatal(status, err)
	}

	jar, _ := cookiejar.New(nil)
	web.Jar = jar
	res, err := web.PostForm("http://"+public+"/_login", url.Values{"password": {"test-password"}})
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(page), "notes.txt") || strings.Contains(string(page), ".env") {
		t.Fatalf("login: %d %s", res.StatusCode, page)
	}

	// Restart the relay: the client must come back by itself.
	r.close()
	r = newRelay(listen(control, nil), listen(public, nil), token)
	defer r.close()
	expect("/notes.txt", "test-password", 200)
}
