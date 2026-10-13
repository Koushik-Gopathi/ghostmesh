# GhostMesh server

One Go program, one file (`main.go`). It does four jobs:

| Job | What it means |
|---|---|
| Signaling | Introduces the laptop and the phone so they can connect directly |
| Location proof | Checks a zero-knowledge proof that the phone is inside the room's area |
| TURN relay | Forwards traffic when a network blocks the direct connection |
| Protection | Rate limits, connection caps, TLS |

Everything about rooms and devices is kept in memory. Nothing is written to disk.

## Run it on your laptop

```bash
go run .
```

It listens on `ws://localhost:8080/ws`. Check it with `http://localhost:8080/healthz`.

On a laptop the TURN relay is off and the location proof is in dev mode, so
the mobile app works exactly as before.

## Test it

```bash
go test ./...
```

39 tests cover signaling, the proof circuit, rate limits, TLS and the relay.

## Location proofs

The circuit proves: *"my location is inside this box, and I made this proof for
this exact challenge"*, without revealing the location.

| File | Who needs it | Secret? |
|---|---|---|
| `zk/geofence.vk` | The server, to check proofs | No |
| `zk/geofence.pk` | Phones, to make proofs | No |

They were made with `go run . zksetup`. Don't run that again unless you mean
to: new keys make every existing proof and app stop working.

Two modes, set with `ZK_MODE`:

| Mode | Behaviour |
|---|---|
| `dev` (default) | Accepts the old placeholder proof. **Not secure.** Real proofs are also verified if a client sends one |
| `enforce` | Every room must have an area. Every join must pass real Groth16 verification |

Make a proof by hand, the way a phone will:

```bash
go run . zkprove -lat 17.385044 -lon 78.486001 -area 17384300,17385700,78485200,78486800 -nonce 123456789
```

The message flow is in `../PROTOCOL.md`.

## Deploy on Render (free, no domain needed)

Render gives the server a free `https://<name>.onrender.com` address with TLS
already set up. `render.yaml` in the repository root holds the settings.

1. Push the repository to GitHub.
2. On render.com: **New > Blueprint**, pick the repository, click **Apply**.
3. When it says "Live", open `https://<name>.onrender.com/healthz`.
4. The website and the app connect to `wss://<name>.onrender.com/ws`.

Limits of the free plan:

- **No TURN relay.** Render does not allow UDP. Devices on the same WiFi or
  hotspot connect fine. Devices on strict, separate networks may not.
- **It sleeps after 15 minutes without visitors.** The next connection takes
  about a minute to wake it. Open `/healthz` just before a demo.

## Deploy to a VPS

You need: a Linux VPS with a public IP, and a domain name whose `A` record
points at that IP.

**1. Open the firewall** (on the VPS and in the provider's panel):

| Port | Protocol | For |
|---|---|---|
| 443 | TCP | `wss://` for the website and app |
| 80 | TCP | Getting the TLS certificate |
| 3478 | UDP | TURN relay |
| 49160-49200 | UDP | Relayed traffic |

**2. Build the Linux program on your laptop** (Git Bash, inside `server/`):

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o ghostmesh-server .
```

**3. Copy three things to the VPS**, keeping this layout:

```
/opt/ghostmesh/ghostmesh-server
/opt/ghostmesh/zk/geofence.vk
/opt/ghostmesh/.env              (a copy of .env.example, filled in)
```

In `.env` set `DOMAIN`, `TURN_PUBLIC_IP` and `ZK_MODE`.

**4. Run it as a service.** Create `/etc/systemd/system/ghostmesh.service`:

```ini
[Unit]
Description=GhostMesh server
After=network-online.target

[Service]
WorkingDirectory=/opt/ghostmesh
EnvironmentFile=/opt/ghostmesh/.env
ExecStart=/opt/ghostmesh/ghostmesh-server
Restart=always
# Lets it use ports 80 and 443 without running as root.
AmbientCapabilities=CAP_NET_BIND_SERVICE
DynamicUser=yes
StateDirectory=ghostmesh
Environment=CERT_CACHE_DIR=/var/lib/ghostmesh/certs

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl enable --now ghostmesh
```

**5. Check it:**

```bash
curl https://YOUR_DOMAIN/healthz
```

```bash
sudo journalctl -u ghostmesh -f
```

The website and the app then connect to `wss://YOUR_DOMAIN/ws`.

### Why these choices

- **TLS is required.** A website served over `https://` is not allowed to open
  a plain `ws://` connection, and without TLS anyone on the same WiFi could
  read the signaling messages.
- **Free hosts like Render or Railway will not work** for the relay: they
  don't allow incoming UDP.
- **`CERT_CACHE_DIR`** keeps the TLS certificate across restarts. Without it
  the server asks Let's Encrypt for a new one every start and can hit their
  rate limit.

## Settings

All settings are environment variables. `.env.example` lists every one with
an explanation.
