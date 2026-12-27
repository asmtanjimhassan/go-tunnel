# tunnel

Share a folder or local web app through your own relay. Go 1.24+, no third-party dependencies.

## Try it on one computer

Set `TUNNEL_TOKEN` and `TUNNEL_PASSWORD` (12+ random characters each):

    export TUNNEL_TOKEN=...            # macOS/Linux
    $env:TUNNEL_TOKEN="..."            # Windows PowerShell

Then, in three terminals:

    go run . share ./shared
    go run . relay
    go run . http 3000

Open http://127.0.0.1:8000 and log in as `guest` with your password.

## Share over the internet

You need a Linux server and a domain name pointing to it. Get a certificate
(for example with `certbot certonly --standalone -d files.example.com`), open
ports 7000 and 8000, then run on the server:

    ./tunnel relay -control 0.0.0.0:7000 -public 0.0.0.0:8000 \
      -cert fullchain.pem -key privkey.pem

On your computer:

    go run . share ./shared
    go run . http -server files.example.com:7000 3000

Visitors open https://files.example.com:8000. Your computer must stay on.

## Request replay

In the `http` terminal, type `list`, then `replay 1`. Requests stay in memory only.

## Limits

One client per relay. Connections idle for 2 minutes are closed. The relay can
read the traffic it forwards, so run it on a server you trust.
