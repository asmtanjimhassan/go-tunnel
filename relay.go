package main

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	heartbeat = 10 * time.Second
	idle      = 2 * time.Minute
	maxConns  = 100
)

type relay struct {
	token           string
	control, public net.Listener
	mu              sync.Mutex
	client          net.Conn
	pending         map[string]chan net.Conn
}

func newRelay(control, public net.Listener, token string) *relay {
	r := &relay{token: token, control: control, public: public, pending: map[string]chan net.Conn{}}
	go accept(public, make(chan struct{}, maxConns), r.visitor)
	go accept(control, make(chan struct{}, 2*maxConns+1), r.handle)
	return r
}

func (r *relay) close() {
	r.control.Close()
	r.public.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.client != nil {
		r.client.Close()
	}
}

// accept handles at most cap(slots) connections at once.
func accept(l net.Listener, slots chan struct{}, handle func(net.Conn)) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				handle(c)
			}()
		default:
			c.Close()
		}
	}
}

// readLine reads byte by byte so no tunnelled data is swallowed.
func readLine(c net.Conn, wait time.Duration) (string, error) {
	c.SetReadDeadline(time.Now().Add(wait))
	defer c.SetReadDeadline(time.Time{})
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

func send(c net.Conn, msg string) error {
	c.SetWriteDeadline(time.Now().Add(timeout))
	defer c.SetWriteDeadline(time.Time{})
	_, err := fmt.Fprintln(c, msg)
	return err
}

// handle serves a control or data connection: "VERB token [id]".
func (r *relay) handle(c net.Conn) {
	defer c.Close()
	line, err := readLine(c, timeout)
	f := strings.Fields(line)
	if err != nil || len(f) < 2 || subtle.ConstantTimeCompare([]byte(f[1]), []byte(r.token)) != 1 {
		return
	}
	switch {
	case f[0] == "DATA" && len(f) == 3:
		if ch := r.take(f[2]); ch != nil {
			done := make(chan net.Conn)
			ch <- &waitConn{c, done}
			<-done // keep c open until the visitor is finished
		}
	case f[0] == "HELLO":
		r.register(c)
	}
}

func (r *relay) register(c net.Conn) {
	r.mu.Lock()
	if r.client != nil {
		r.client.Close() // the newest client wins
	}
	r.client = c
	send(c, "OK")
	r.mu.Unlock()
	log.Print("client connected")

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(heartbeat)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				r.mu.Lock()
				send(c, "PING")
				r.mu.Unlock()
			}
		}
	}()
	for {
		if _, err := readLine(c, 3*heartbeat); err != nil {
			break
		}
	}
	r.mu.Lock()
	if r.client == c {
		r.client = nil
	}
	r.mu.Unlock()
	log.Print("client disconnected")
}

func (r *relay) visitor(v net.Conn) {
	defer v.Close()
	id, ch := rand.Text(), make(chan net.Conn, 1)

	r.mu.Lock()
	if r.client == nil {
		r.mu.Unlock()
		return
	}
	r.pending[id] = ch
	send(r.client, "OPEN "+id)
	r.mu.Unlock()

	select {
	case data := <-ch:
		pipe(v, data)
	case <-time.After(timeout):
		if r.take(id) == nil { // the data connection has just arrived
			(<-ch).Close()
		}
	}
}

func (r *relay) take(id string) chan net.Conn {
	r.mu.Lock()
	defer r.mu.Unlock()
	ch := r.pending[id]
	delete(r.pending, id)
	return ch
}

type waitConn struct {
	net.Conn
	done chan net.Conn
}

func (w *waitConn) Close() error {
	err := w.Conn.Close()
	close(w.done)
	return err
}

func (w *waitConn) CloseWrite() error { return closeWrite(w.Conn) }

func closeWrite(c net.Conn) error {
	if h, ok := c.(interface{ CloseWrite() error }); ok {
		return h.CloseWrite()
	}
	return c.Close()
}

// pipe copies both ways and gives up after a long silence.
func pipe(a, b net.Conn) {
	var wg sync.WaitGroup
	touch := func() {
		a.SetDeadline(time.Now().Add(idle))
		b.SetDeadline(time.Now().Add(idle))
	}
	touch()
	for _, p := range [][2]net.Conn{{a, b}, {b, a}} {
		wg.Add(1)
		go func(dst, src net.Conn) {
			defer wg.Done()
			buf := make([]byte, 32<<10)
			for {
				n, err := src.Read(buf)
				if n > 0 {
					touch()
					if _, werr := dst.Write(buf[:n]); werr != nil {
						break
					}
				}
				if err != nil {
					break
				}
			}
			closeWrite(dst)
		}(p[0], p[1])
	}
	wg.Wait()
	a.Close()
	b.Close()
}
