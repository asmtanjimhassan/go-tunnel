package main

import (
	"bufio"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
)

func clientTLS(server, ca string) *tls.Config {
	if loopback(server) {
		return nil
	}
	conf := &tls.Config{}
	if ca != "" {
		pem, err := os.ReadFile(ca)
		check(err)
		conf.RootCAs = x509.NewCertPool()
		conf.RootCAs.AppendCertsFromPEM(pem)
	}
	return conf
}

// share starts the file site and whatever makes it reachable.
func share(dir string, cloudflare bool, server, ca string) {
	password := os.Getenv("TUNNEL_PASSWORD")
	if password == "" {
		password = rand.Text()
		log.Printf("password for this session: %s", password)
	} else {
		password = secret("TUNNEL_PASSWORD")
	}
	h, _, err := shareHandler(dir, password) // open until exit
	check(err)
	l := listen("127.0.0.1:0", nil)
	local := l.Addr().(*net.TCPAddr).String()
	s := &http.Server{Handler: h, ReadHeaderTimeout: timeout}

	switch {
	case cloudflare:
		cmd := exec.Command("cloudflared", "tunnel", "--url", "http://"+local)
		out, err := cmd.StderrPipe()
		check(err)
		check(cmd.Start()) // fails if cloudflared is not installed
		go func() {
			re := regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)
			for sc := bufio.NewScanner(out); sc.Scan(); {
				if u := re.FindString(sc.Text()); u != "" {
					log.Printf("public address: %s", u)
				}
			}
			log.Fatalf("cloudflared stopped: %v", cmd.Wait())
		}()
	case server != "":
		c := &client{server: server, local: local, token: secret("TUNNEL_TOKEN"), tls: clientTLS(server, ca)}
		go c.run()
		host, _, err := net.SplitHostPort(server)
		check(err)
		log.Printf("address once connected: https://%s:8000 (relay's public port)", host)
	default:
		token := rand.Text()
		r := newRelay(listen("127.0.0.1:0", nil), listen("127.0.0.1:8000", nil), token)
		go (&client{server: r.control.Addr().String(), local: local, token: token}).run()
		log.Print("this computer only: http://127.0.0.1:8000")
	}
	log.Fatal(s.Serve(l))
}
