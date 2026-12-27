<div align="center">

# 🚀 go-tunnel

### Your computer is the cloud.

**Send big files straight from your own PC to anyone, anywhere.**<br>
No uploading first. No account. Just a link and a password.

<a href="https://github.com/asmtanjimhassan/go-tunnel/releases/latest/download/tunnel-windows.zip"><img src="https://img.shields.io/badge/Download-Windows-0078D4?style=for-the-badge" alt="Download for Windows"></a>
<a href="https://github.com/asmtanjimhassan/go-tunnel/releases/latest/download/tunnel-macos-apple.zip"><img src="https://img.shields.io/badge/Download-macOS-000000?style=for-the-badge&logo=apple" alt="Download for macOS"></a>
<a href="https://github.com/asmtanjimhassan/go-tunnel/releases/latest/download/tunnel-linux.zip"><img src="https://img.shields.io/badge/Download-Linux-E95420?style=for-the-badge&logo=linux&logoColor=white" alt="Download for Linux"></a>

<sub><a href="https://github.com/asmtanjimhassan/go-tunnel/releases/latest/download/tunnel-macos-intel.zip">Intel Mac</a> · <a href="https://github.com/asmtanjimhassan/go-tunnel/releases/latest/download/tunnel-linux-arm.zip">ARM Linux</a></sub>

[Quick start](#quick-start) · [Features](#features) · [How it works](#how-it-works) · [Security](#security)

</div>

---

## Why tunnel?

Uploading hundreds of files to cloud storage takes time and space. With go-tunnel, they stay where they are
and users download them directly from your computer, through a relay.

## Features

| | |
|---|---|
| 🔒 **Password protected** | A clean sign-in page for your users |
| 📱 **Works on any device** | Phone or computer, just a browser |
| ⏯️ **Resumable downloads** | Continue an interrupted file instead of restarting |
| ⏳ **Expiring links** | Share one file without sharing your password |
| 📦 **Folder download** | Get a whole folder as a ZIP |
| ✅ **Checksums** | Verify that files arrived intact |
| 📋 **Download log** | See what was downloaded and when |
| 🏠 **Self-hostable** | Run your own relay when you want full control |

## How it works

    user's browser --HTTPS--> public relay <--connection opened by your computer-- your computer
                              (Cloudflare or your server)                          (website + files)

The relay passes requests to your computer, which sends the files back. No router setup is needed.
Your computer must stay on, awake and online while users download.

## Quick start

No programming tools are needed.

### Step 1: Download

Click the button for your system above. Then extract the ZIP (on Windows: right-click, **Extract All**).
You get a `tunnel` folder containing the program and a folder named `shared`.

### Step 2: Add your files

Copy the files you want to share into `shared`. Anyone with the password can download all of them.

### Step 3: Install cloudflared (once)

This free program from Cloudflare gives you a public web address.

**Windows:** open PowerShell from the Start menu and run:

    winget install --id Cloudflare.cloudflared

Then close PowerShell.

**macOS:** install [Homebrew](https://brew.sh), then run `brew install cloudflared` in Terminal.

**Linux (Debian/Ubuntu, 64-bit Intel or AMD):**

    curl -LO https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-amd64.deb
    sudo dpkg -i cloudflared-linux-amd64.deb

For other systems, see [Cloudflare's downloads](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/).

### Step 4: Start sharing

**Windows:** open the extracted folder that contains `tunnel.exe`, click the address bar, type `powershell`, press Enter and run:

    .\tunnel.exe share -cloudflare .\shared

**macOS / Linux:** open Terminal in that folder and run:

    ./tunnel share -cloudflare ./shared

macOS may block the program because it is not signed. If you trust this download, run
`xattr -d com.apple.quarantine tunnel` once. On Windows, you may need to choose **More info**, then **Run anyway**.

### Step 5: Send the address and password

The window shows two things you need:

- `password for this session:` followed by the password
- `public address:` followed by a link ending in `trycloudflare.com`

Send both to your users. They open the link, enter the password and download.

### Step 6: Stop

Press `Ctrl+C`. Your files are no longer reachable. The next start gives a new address.

## Everyday use

| To do this | Do this |
|---|---|
| Share one file without the password | Choose a duration and click **Share link** |
| Download a whole folder | Click **Download folder as ZIP** |
| See who downloaded | Open `downloads.log` |
| Choose your own password | Set `TUNNEL_PASSWORD` (12 to 128 characters) before starting |

Windows: `$env:TUNNEL_PASSWORD="your-long-password"`
macOS / Linux: `export TUNNEL_PASSWORD="your-long-password"`

## Advanced: your own relay

For a fixed address, run the relay on an Ubuntu server with a public IP (64-bit Intel or AMD).

1. Point a domain to the server. A free [Duck DNS](https://www.duckdns.org) name works.
2. Open TCP ports 80, 7000 and 8000 in the server's firewall.
3. Sign in with `ssh root@SERVER_IP`, then run:

        apt update && apt install -y certbot unzip
        curl -LO https://github.com/asmtanjimhassan/go-tunnel/releases/latest/download/tunnel-linux.zip
        unzip tunnel-linux.zip
        install -m 755 tunnel/tunnel /usr/local/bin/tunnel
        certbot certonly --standalone -d NAME.duckdns.org
        echo "TUNNEL_TOKEN=$(openssl rand -hex 32)" > /etc/tunnel.env
        chmod 600 /etc/tunnel.env
        cat /etc/tunnel.env

4. Run `nano /etc/systemd/system/tunnel.service`, paste this, replace `NAME` and save:

        [Unit]
        Description=tunnel relay
        After=network-online.target
        Wants=network-online.target

        [Service]
        DynamicUser=yes
        EnvironmentFile=/etc/tunnel.env
        LoadCredential=cert:/etc/letsencrypt/live/NAME.duckdns.org/fullchain.pem
        LoadCredential=key:/etc/letsencrypt/live/NAME.duckdns.org/privkey.pem
        ExecStart=/usr/local/bin/tunnel relay -control 0.0.0.0:7000 -public 0.0.0.0:8000 -cert %d/cert -key %d/key
        Restart=always

        [Install]
        WantedBy=multi-user.target

5. Start the relay and set it to reload after certificate renewal:

        systemctl daemon-reload
        systemctl enable --now tunnel
        printf '#!/bin/sh\nsystemctl restart tunnel\n' > /etc/letsencrypt/renewal-hooks/deploy/tunnel
        chmod +x /etc/letsencrypt/renewal-hooks/deploy/tunnel

6. On your computer (Windows shown; use `export` and `./tunnel` elsewhere):

        $env:TUNNEL_TOKEN="token-from-the-server"
        .\tunnel.exe share -server NAME.duckdns.org:7000 .\shared

Users open `https://NAME.duckdns.org:8000`.

## Troubleshooting

| Problem | Solution |
|---|---|
| `cloudflared` is not recognized | Close all terminals and reopen, or restart the computer |
| `set TUNNEL_PASSWORD to 12-128 characters` | Use a longer password |
| Error 502 | Check that the sharing window is still open |
| `relay refused the connection` | Use the same token as the server |

## Large files

Users can resume an interrupted download: `curl -C - -u guest -O FILE_ADDRESS`.
They can compare the result with the SHA-256 shown on the page.

## Security

- Share only a folder made for this purpose. Hidden files are not served.
- Restarting sharing cancels all links and sign-ins.
- Cloudflare or your relay server can read the traffic.
- Cloudflare quick tunnels have no uptime guarantee and are meant for testing and light use.
- This software has not been security audited. Do not use it for sensitive data.

## Build from source

Requires Go 1.24 or newer: `go build -o tunnel .` (Windows: `go build -o tunnel.exe .`)
