# GhostMesh server

One Go program, one file (`main.go`). It does three jobs:

| Job | What it means |
|---|---|
| Signaling | Introduces the laptop and the phone so they can connect directly |
| Location proof | Checks a zero-knowledge proof that the phone is inside the room's area |
| Protection | Rate limits and connection caps |

Everything about rooms and devices is kept in memory. Nothing is written to disk.

## Run it on your laptop

```bash
go run .
```

It listens on `ws://localhost:8080/ws`. Check it with `http://localhost:8080/healthz`.

## Test it

```bash
go test ./...
```

33 tests cover signaling, the proof circuit and the rate limits.

## Deploy on Render (free, no domain needed)

Render gives the server a free `https://<name>.onrender.com` address with TLS
already set up. `render.yaml` in the repository root holds the settings.

1. Push the repository to GitHub.
2. On render.com: **New > Blueprint**, pick the repository, click **Apply**.
3. When it says "Live", open `https://<name>.onrender.com/healthz`.
4. The website and the app connect to `wss://<name>.onrender.com/ws`.

Limits of the free plan:

- **It sleeps after 15 minutes without visitors.** The next connection takes
  about a minute to wake it. Open `/healthz` just before a demo.
- **There is no relay.** Two devices on the same WiFi or hotspot connect fine.
  Devices on strict, separate networks may fail to reach each other.

## Location proofs

The circuit proves: *"my location is inside this box, and I made this proof for
this exact challenge"*, without revealing the location.

| File | Who needs it | Secret? |
|---|---|---|
| `zk/geofence.vk` | The server, to check proofs | No |
| `zk/geofence.pk` | Phones, to make proofs | No |

The server only **checks** proofs. The code that **makes** one is in
`main_test.go` (`ProveLocation`), and is the reference for the phone's prover.

Two modes, set with `ZK_MODE`:

| Mode | Behaviour |
|---|---|
| `dev` (default) | Accepts the old placeholder proof. **Not secure.** Real proofs are also verified if a client sends one |
| `enforce` | Every room must have an area. Every join must pass real Groth16 verification |

The message flow is in `../PROTOCOL.md`.

## Settings

All are environment variables, and all are optional.

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | Port to listen on. Render sets this itself |
| `ZK_MODE` | `dev` | `dev` or `enforce` (see above) |
| `ZK_VKEY_PATH` | `zk/geofence.vk` | The verifying key file |
| `TRUST_PROXY` | `false` | Set `true` behind a proxy such as Render, so rate limits see each visitor's real address |
| `ALLOWED_ORIGINS` | any | Comma-separated websites allowed to connect. Phone apps are always allowed |
