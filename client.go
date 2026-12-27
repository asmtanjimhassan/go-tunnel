package main

import (
	"crypto/tls"
	"errors"
	"log"
	"net"
	"strings"
	"time"
)

type client struct {
	server, local, token string
	tls                  *tls.Config
}

func (c *client) dial() (net.Conn, error) {
	d := &net.Dialer{Timeout: timeout}
	if c.tls != nil {
		return tls.DialWithDialer(d, "tcp", c.server, c.tls)
	}
	return d.Dial("tcp", c.server)
}

// run reconnects for ever, waiting longer after each failure.
func (c *client) run() {
	wait := time.Second
	for {
		start := time.Now()
		err := c.session()
		if time.Since(start) > time.Minute {
			wait = time.Second
		}
		log.Printf("%v; retrying in %v", err, wait)
		time.Sleep(wait)
		wait = min(2*wait, 30*time.Second)
	}
}

func (c *client) session() error {
	conn, err := c.dial()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := send(conn, "HELLO "+c.token); err != nil {
		return err
	}
	if line, err := readLine(conn, timeout); err != nil || line != "OK" {
		return errors.New("relay refused the connection (check the token)")
	}
	log.Print("connected to relay")
	for {
		line, err := readLine(conn, 3*heartbeat)
		if err != nil {
			return err
		}
		if line == "PING" {
			send(conn, "PONG")
		} else if id, ok := strings.CutPrefix(line, "OPEN "); ok {
			go c.open(id)
		}
	}
}

func (c *client) open(id string) {
	app, err := net.DialTimeout("tcp", c.local, timeout)
	if err != nil {
		log.Print(err)
		return
	}
	data, err := c.dial()
	if err == nil {
		err = send(data, "DATA "+c.token+" "+id)
	}
	if err != nil {
		log.Print(err)
		app.Close()
		return
	}
	pipe(app, data)
}
