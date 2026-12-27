// Command tunnel is a local-only demo of a reverse TCP tunnel.
package main

import (
	"crypto/rand"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// Loopback only: there is no authentication or TLS yet.
const (
	controlAddr = "127.0.0.1:7000"
	publicAddr  = "127.0.0.1:8000"
	timeout     = 10 * time.Second
)

func main() {
	switch {
	case len(os.Args) == 2 && os.Args[1] == "relay":
		control, public := listen(controlAddr), listen(publicAddr)
		log.Printf("visitors: http://%s", publicAddr)
		serveRelay(control, public)
	case len(os.Args) == 3 && os.Args[1] == "http":
		log.Fatal(runClient(controlAddr, "127.0.0.1:"+os.Args[2]))
	default:
		fmt.Println("usage: tunnel relay | tunnel http <port>")
		os.Exit(2)
	}
}

func listen(addr string) net.Listener {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	return l
}

// readLine reads one byte at a time so no tunnelled data is swallowed.
func readLine(c net.Conn) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for len(line) < 256 {
		if _, err := io.ReadFull(c, b); err != nil {
			return "", err
		}
		if b[0] == '\n' {
			return string(line), nil
		}
		line = append(line, b[0])
	}
	return "", fmt.Errorf("line too long")
}

type relay struct {
	mu      sync.Mutex
	client  net.Conn
	pending map[string]net.Conn // visitors waiting for a data connection
}

func serveRelay(control, public net.Listener) {
	r := &relay{pending: map[string]net.Conn{}}
	go accept(public, r.visitor)
	accept(control, r.control)
}

func accept(l net.Listener, handle func(net.Conn)) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go handle(c)
	}
}

func (r *relay) control(c net.Conn) {
	c.SetReadDeadline(time.Now().Add(timeout))
	line, err := readLine(c)
	if err != nil {
		c.Close()
		return
	}
	c.SetReadDeadline(time.Time{})

	if id, ok := strings.CutPrefix(line, "DATA "); ok {
		if v := r.take(id); v != nil {
			pipe(v, c)
		} else {
			c.Close()
		}
		return
	}

	r.mu.Lock()
	if line != "HELLO" || r.client != nil {
		r.mu.Unlock()
		c.Close()
		return
	}
	r.client = c
	fmt.Fprintln(c, "OK")
	r.mu.Unlock()
	log.Print("client connected")

	io.Copy(io.Discard, c) // blocks until the client goes away
	r.mu.Lock()
	r.client = nil
	r.mu.Unlock()
	c.Close()
	log.Print("client disconnected")
}

func (r *relay) visitor(v net.Conn) {
	id := rand.Text()

	r.mu.Lock()
	if r.client == nil {
		r.mu.Unlock()
		v.Close()
		return
	}
	r.pending[id] = v
	r.client.SetWriteDeadline(time.Now().Add(timeout))
	fmt.Fprintln(r.client, "OPEN "+id)
	r.mu.Unlock()

	time.AfterFunc(timeout, func() {
		if v := r.take(id); v != nil {
			v.Close()
		}
	})
}

func (r *relay) take(id string) net.Conn {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.pending[id]
	delete(r.pending, id)
	return v
}

func runClient(server, local string) error {
	c, err := net.Dial("tcp", server)
	if err != nil {
		return err
	}
	defer c.Close()
	fmt.Fprintln(c, "HELLO")
	if line, err := readLine(c); err != nil || line != "OK" {
		return fmt.Errorf("relay refused the connection")
	}
	log.Printf("forwarding to %s", local)

	for {
		line, err := readLine(c)
		if err != nil {
			return fmt.Errorf("lost relay: %w", err)
		}
		if id, ok := strings.CutPrefix(line, "OPEN "); ok {
			go open(server, local, id)
		}
	}
}

func open(server, local, id string) {
	app, err := net.Dial("tcp", local)
	if err != nil {
		log.Print(err)
		return // the relay times the visitor out
	}
	data, err := net.Dial("tcp", server)
	if err != nil {
		log.Print(err)
		app.Close()
		return
	}
	fmt.Fprintln(data, "DATA "+id)
	pipe(app, data)
}

// pipe copies both ways, closing each direction separately.
func pipe(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	copyHalf := func(dst, src net.Conn) {
		defer wg.Done()
		io.Copy(dst, src)
		dst.(*net.TCPConn).CloseWrite()
	}
	go copyHalf(a, b)
	go copyHalf(b, a)
	wg.Wait()
	a.Close()
	b.Close()
}
