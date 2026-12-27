// Command tunnel shares a folder or local web app through your own relay.
package main

import (
	"crypto/tls"
	"crypto/x509"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

const usage = `usage:
  tunnel share <folder>
  tunnel relay [-control addr] [-public addr] [-cert file -key file]
  tunnel http  [-server host:port] [-ca file] <port>
relay and http need TUNNEL_TOKEN; share needs TUNNEL_PASSWORD.`

func main() {
	if len(os.Args) < 2 {
		log.Fatal(usage)
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	controlAddr := fs.String("control", "127.0.0.1:7000", "relay control address")
	publicAddr := fs.String("public", "127.0.0.1:8000", "relay visitor address")
	cert := fs.String("cert", "", "TLS certificate")
	key := fs.String("key", "", "TLS key")
	server := fs.String("server", "127.0.0.1:7000", "relay to connect to")
	ca := fs.String("ca", "", "extra trusted certificate (self-signed relay)")
	fs.Parse(os.Args[2:])

	switch {
	case os.Args[1] == "share" && fs.NArg() == 1:
		h, err := shareHandler(fs.Arg(0), secret("TUNNEL_PASSWORD"))
		check(err)
		log.Print("sharing on http://127.0.0.1:3000 (user: guest)")
		s := &http.Server{Addr: "127.0.0.1:3000", Handler: h, ReadHeaderTimeout: timeout}
		log.Fatal(s.ListenAndServe())
	case os.Args[1] == "relay":
		token := secret("TUNNEL_TOKEN")
		var conf *tls.Config
		if *cert != "" {
			c, err := tls.LoadX509KeyPair(*cert, *key)
			check(err)
			conf = &tls.Config{Certificates: []tls.Certificate{c}}
		} else if !loopback(*controlAddr) || !loopback(*publicAddr) {
			log.Fatal("a public address needs -cert and -key")
		}
		newRelay(listen(*controlAddr, conf), listen(*publicAddr, conf), token)
		log.Print("relay running")
		select {}
	case os.Args[1] == "http" && fs.NArg() == 1:
		c := &client{server: *server, token: secret("TUNNEL_TOKEN")}
		if !loopback(*server) {
			c.tls = &tls.Config{}
			if *ca != "" {
				pem, err := os.ReadFile(*ca)
				check(err)
				c.tls.RootCAs = x509.NewCertPool()
				c.tls.RootCAs.AppendCertsFromPEM(pem)
			}
		}
		in, err := newInspector("127.0.0.1:" + fs.Arg(0))
		check(err)
		c.local = in.addr
		go in.console(os.Stdin, os.Stdout)
		c.run()
	default:
		log.Fatal(usage)
	}
}

const timeout = 10 * time.Second

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func secret(name string) string {
	s := os.Getenv(name)
	if len(s) < 12 || len(s) > 128 {
		log.Fatalf("set %s to 12-128 characters", name)
	}
	return s
}

func loopback(addr string) bool {
	host, _, _ := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

func listen(addr string, conf *tls.Config) net.Listener {
	l, err := net.Listen("tcp", addr)
	check(err)
	if conf != nil {
		return tls.NewListener(l, conf)
	}
	return l
}
