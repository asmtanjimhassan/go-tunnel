# tunnel

A small reverse TCP tunnel in Go, with no third-party dependencies. Needs Go 1.24+.

**Local demo only:** no TLS or authentication yet. It listens on 127.0.0.1.

Run each in its own terminal:

    python -m http.server 3000 --bind 127.0.0.1
    go run . relay
    go run . http 3000

Then open http://127.0.0.1:8000
