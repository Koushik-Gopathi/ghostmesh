# GhostMesh protocol

What the mobile app sends and expects. The website and the Go server must match
this, or the two sides will connect to the server but never to each other.

## 1. Signaling (through the Go server, over WebSocket)

Every message is one JSON object:

```json
{ "type": "...", "roomId": "abc123", "senderId": "...", "payload": { } }
```

| Step | Who sends | `type` | `payload` |
|---|---|---|---|
| Create the room | Website | `create_room` | `{ "area": { ... } }`, or none for a room with no location gate |
| Server confirms | Server | `room_created` | `{ "status": "ready", "iceServers": [ ... ] }` |
| Join the room | App | `join_room` | see section 4 |
| Server lets the app in | Server | `room_joined` | `{ "status": "ready", "iceServers": [ ... ] }` |
| Server tells the website | Server | `peer_joined` | none |
| WebRTC offer | Website | `offer` | `{ "type": "offer", "sdp": "..." }` |
| WebRTC answer | App | `answer` | `{ "type": "answer", "sdp": "..." }` |
| ICE candidates | Both | `ice_candidate` | `{ "candidate": "...", "sdpMid": "0", "sdpMLineIndex": 0 }` |

**Use the `iceServers` you are given.** Pass the list straight into
`new RTCPeerConnection({ iceServers })`. It holds the server's STUN address and
its TURN relay with a temporary password. Without it, strict networks (college
WiFi, many mobile carriers) cannot connect. If the list is missing, the relay
is switched off on that server, so fall back to a public STUN server.

Notes:

- The website should create the offer as soon as it receives `peer_joined`.
  It must call `createDataChannel(...)` **before** `createOffer()`.
- If the app receives no offer within 4 seconds, it sends its own `offer`
  and the website should reply with an `answer`.
- The `payload` for offer and answer is exactly what `pc.localDescription`
  gives you. For ICE it is `event.candidate.toJSON()`.
- The app also accepts `{ "sdp": { "type", "sdp" } }` and `{ "candidate": { ... } }`.

## 2. File transfer (over the WebRTC data channel, not the server)

Set `channel.binaryType = "arraybuffer"` on the website.

For each file, in this order:

1. **Text:** `{"type":"file-meta","id":"1","name":"notes.pdf","size":4404019,"mimeType":"application/pdf"}`
2. **Binary:** the file's bytes, in pieces of **16 KB** (16384 bytes)
3. **Text:** `{"type":"file-end","id":"1"}`

If the sender cancels: `{"type":"file-cancel","id":"1"}`.

The app sends files this way, and it reads incoming files this way too.
When receiving, the app is forgiving: any text message with a `name` and a
`size` starts a file, and the file is finished when `size` bytes have arrived,
even without a `file-end`.

Before sending each piece, check `channel.bufferedAmount`. If it is above
about 1 MB, wait for it to drop before sending more, or a large file will
fill up memory.

## 3. Server messages to handle

| `type` | Sent to | Meaning |
|---|---|---|
| `room_created` | Website | The room exists. Show the QR |
| `challenge` | App | Prove your location (section 4) |
| `room_joined` | App | The server let the app in |
| `peer_joined` | Website | The app joined. Create the WebRTC offer now |
| `peer_left` | Whoever is still there | The other device disconnected. `payload.roomClosed` is `true` when the room is gone |
| `room_expired` | Website | Nobody joined within 10 minutes. Create a new room |
| `error` | Sender | Something was refused. `payload.message` says why |

Rules the server enforces:

- Room IDs must be 4 to 64 characters: letters, digits, `-` or `_`.
- One connection can create or join only one room.
- A room holds two devices. A third gets `error` ("room is full").
- Messages are routed by connection. The `roomId` and `senderId` inside
  `offer`, `answer` and `ice_candidate` are ignored, so they cannot be faked.
- Limits per address: connections, rooms created, join attempts, and messages
  per second. Going over gets an `error` ("too many ..."), or HTTP 429 when
  opening a connection.

## 4. Location proof

The area is a rectangle in **microdegrees** (degrees multiplied by 1,000,000):

```json
{ "minLat": 17384300, "maxLat": 17385700, "minLon": 78485200, "maxLon": 78486800 }
```

The server runs in one of two modes (`ZK_MODE`).

### `enforce`: the real check

1. Website sends `create_room` with `payload.area`. A room without an area is refused.
2. App sends `join_room` with **no payload**.
3. Server replies `challenge`:
   ```json
   { "nonce": "2492238389534609...", "area": { ... }, "expiresIn": 60 }
   ```
4. App makes a Groth16 proof (private: its latitude and longitude; public:
   the area and the nonce) and sends:
   ```json
   { "type": "proof", "roomId": "abc123", "senderId": "...", "payload": { "proof": "<base64>" } }
   ```
5. Server verifies it and replies `room_joined`, or `error`.

A challenge works once and expires after 60 seconds. A wrong answer uses it up:
send `join_room` again for a new one. The proof is bound to the nonce and the
area, so an old proof, or a proof for a different area, is rejected.

The circuit, the keys (`server/zk/`) and a command-line prover live in the
server: `go run . zkprove ...` makes a proof the same way a phone must.

### `dev`: for development only

The old placeholder still works: send `join_room` with
`payload: { "proof": { ... }, "publicSignals": ["1"] }` and the server lets
you in without checking anything. **This is not secure.** It exists because the
phone cannot make real proofs yet. In dev mode a room with an area also accepts
the real flow above, if the app sends `join_room` with no payload.
