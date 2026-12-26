# GhostMesh: specs for unfinished work

Status as of branch `feat/no-website-specs`. Working today: scan QR, join room, direct
WebRTC link, send small files phone → laptop.

Done so far: spec 4 (`df254bc`), spec 11 (`f310e5e`), and part of spec 1 (`1f321bb`).
None of these are installed on the phone yet: that needs a rebuild.

Time estimates assume an experienced developer working with the existing code
and the laptop setup already working. For someone learning the tools, expect
2–4× longer. Each native change needs an app rebuild (1–25 min on this laptop).

| # | Spec | Priority | Estimate | Needs the website too? | Status |
|---|---|---|---|---|---|
| 1 | [Video and large files](#1-video-and-large-files) | High | 3–4 h | Yes (receiving side) | App side done; website side left |
| 2 | [Stay connected in the background](#2-stay-connected-in-the-background) | High | 3–5 h | No | Built, not tested on a phone |
| 3 | [Use the Render server everywhere](#3-use-the-render-server-everywhere) | High | 15 min | Yes (one line) | Waiting on the website |
| 4 | [Honest "Verifying" screen](#4-honest-verifying-screen) | High | 15 min | No | **Done** |
| 5 | [Laptop → phone transfer](#5-laptop--phone-transfer) | High | 30 min – 2 h | Yes | Not started |
| 6 | [Location proof on the phone](#6-location-proof-on-the-phone) | Medium | 5–7 h | Yes (send areas) | App side done, not tested on a phone |
| 7 | [Seal setup messages with the QR secret](#7-seal-setup-messages-with-the-qr-secret) | Medium | 4–6 h | Yes | Not started |
| 8 | [Relay for strict networks](#8-relay-for-strict-networks) | Medium | 1–3 h | No | Server + app ready; needs TURN account |
| 9 | [Resume interrupted transfers](#9-resume-interrupted-transfers) | Low | 4–6 h | Yes | Not started |
| 10 | [Error codes instead of English text](#10-error-codes-instead-of-english-text) | Low | 1 h | Yes | **Done** |
| 11 | [App icon and splash](#11-app-icon-and-splash) | Low | 30 min | No | **Done** |
| 12 | [Tests](#12-tests) | Low | 4 h | No | **Done** |
| 13 | [iPhone app](#13-iphone-app) | Later | 1–2 days | No | Not started |

**Remaining for 1–5 (a solid demo): about 1 day. Everything left except iPhone: about 4 days.**

---

## 1. Video and large files

**App side done:** pick without copying, real size, unreadable-file message,
speed and time left, with tests. Left: the website writes big files to disk.

**Earlier status: partly done.** Cause 2 (size 0) is fixed in `1f321bb`: the app reads
the size from disk when the picker gives none, and announces the on-disk size.
Causes 1 and 3 remain.

**Problem.** Small files send, videos fail. Not yet confirmed with a phone log,
but the code shows three likely causes:

1. **The picker copies the whole video before returning.** `send.tsx` calls
   `getDocumentAsync({ copyToCacheDirectory: true })`. For a 200 MB video that
   copy takes many seconds while the Files app is on screen and GhostMesh is in
   the background. The phone freezes background apps (spec 2), the link drops,
   and Send then fails with "channel closed".
2. **The size can be reported as 0.** The `file-meta` message uses the size
   from the picker (`asset.size ?? 0`). Some sources (Google Photos, cloud
   files) don't report a size. A receiver told "size 0" treats the file as
   finished before any bytes arrive.
3. **The receiver may hold the whole video in memory.** If the website builds
   one big `Blob` from every piece, a large video can exhaust the browser tab's
   memory.

**Goal.** Send a 500 MB video phone → laptop on the same WiFi.

**Approach.**
- Pick without copying (`copyToCacheDirectory: false`) and read the original
  `content://` file directly with `expo-file-system` in read-only mode.
- Open the file first and put its **real size on disk** in `file-meta`.
- Show a clear message for files the source can't read (cloud-only photos).
- Website: write incoming pieces to disk as they arrive
  (`showSaveFilePicker` / File System Access API), or keep a size limit.
- Show the send speed and time left on the progress screen.

**Done when.**
- A 500 MB video arrives on the laptop and plays.
- `file-meta` never says size 0 for a non-empty file.
- Picking a file takes under 2 seconds, whatever its size.

**Files.** `src/app/send.tsx`, `src/lib/transfer.ts`, `src/lib/outbox.ts`, website receiver.

**Estimate.** 2–3 h app, 1 h website.

---

## 2. Stay connected in the background

**Status: built, not yet tested on a phone.** A small local native module
(`modules/keep-alive`) runs an Android foreground service with a "Keeping your
room open" notification from the moment the app connects until the room
closes. The send screen keeps the screen on (`expo-keep-awake`).

**Problem.** Vivo (and many Android phones) freeze an app a few seconds after
it leaves the screen. Opening the file picker, or the screen locking, freezes
GhostMesh and the link drops after about 20 seconds.

**Goal.** The link survives the file picker, a locked screen, and a transfer
that takes minutes.

**Approach.** An Android *foreground service*: while a room is open the app
shows a "GhostMesh: transfer in progress" notification, which tells Android to
keep it running. Use a library such as `@notifee/react-native` or a small
config plugin. Also keep the screen awake during a transfer
(`expo-keep-awake`).

**Done when.**
- Open the file picker, wait 2 minutes, come back: still connected.
- Lock the phone during a 200 MB transfer: it completes.
- The notification disappears when the room closes.

**Estimate.** 3–5 h (native library + rebuilds + testing on the phone).

---

## 3. Use the Render server everywhere

**Problem.** The app's server address is fixed at build time. It currently
points at Anand's laptop (`ws://10.37.102.223:8080/ws`), so every IP change
needs a rebuild and the app only works on that one network.

**Approach.** Website uses `wss://ghostmesh-server.onrender.com/ws`. Delete
`.env.local` in the app and rebuild.

**Done when.** Phone on mobile data and laptop on WiFi both reach the server;
`/healthz` shows the room while the QR is on screen.

**Estimate.** 15 min (after Anand changes one line).

---

## 4. Honest "Verifying" screen

**Status: done** in `df254bc`. The screen says "Joining the room" and states that
location isn't proved yet. The text is marked temporary until spec 6.

**Problem.** The screen says *"Your location is proved without sending it to
the server."* No location is read or proved yet (spec 6).

**Approach.** Change the text to "Joining the room…" until spec 6 is done.

**Estimate.** 15 min including the rebuild.

---

## 5. Laptop → phone transfer

**Problem.** Receiving on the phone is built (`transfer.ts`, Received screen)
but has never been tested with the website.

**Approach.** Send a photo and a PDF from the website. If they don't arrive,
compare the website's message format with `PROTOCOL.md` section 2 and adjust
whichever side differs.

**Done when.** A file sent from the website appears under *Received files* and
opens from the share sheet.

**Estimate.** 30 min to test; 1–2 h more if the formats need matching.

---

## 6. Location proof on the phone

**Status: app side done, not yet tested on a phone.** The circuit moved to
`server/geofence`; `server/cmd/prover-wasm` compiles it to WebAssembly; the app
reads GPS (`src/lib/location.ts`, refuses fake GPS and readings rougher than
100 m), proves in a hidden web view (`src/components/prover-host.tsx`) and
answers the challenge. Checked in Chromium: 3.5 s to start, 0.7 s per proof,
and the server accepts it. Left: the website sends `payload.area`, then the
server switches to `ZK_MODE=enforce`. Try it now with
`node scripts/demo-area-room.js <lat> <lon>`.

**Problem.** The phone reads no GPS and sends a fixed placeholder proof. The
server runs in `ZK_MODE=dev` and lets anyone in.

**Goal.** The phone proves it is inside the room's area without sending its
coordinates, and the server runs in `ZK_MODE=enforce`.

**Approach.**
1. Read GPS with `expo-location`; refuse positions Android marks as mocked.
2. Compile the existing Go prover (`GeofenceCircuit` in `server/main.go`, code
   in git commit `9f1d82c`, `main_test.go`, `ProveLocation`) to WebAssembly.
3. Run it in a hidden `react-native-webview` with `zk/geofence.pk`.
4. On a `challenge` message, prove with (lat, lon, area, nonce) and send
   `{ "type": "proof", "payload": { "proof": "<base64>" } }`.
5. Website sends `payload.area` with `create_room`.

**Done when.** Inside the area: joins. Outside: refused. A replayed or edited
proof: refused. Coordinates never appear in any network message.

**Estimate.** 5–7 h. Proving speed on the phone is unknown (likely 2–5 s).

---

## 7. Seal setup messages with the QR secret

**Problem.** The QR carries a secret, but it is never used. The server can read
the WebRTC setup messages and could, in theory, sit in the middle.

**Approach.** Encrypt each `offer`, `answer` and `ice_candidate` payload with
XChaCha20-Poly1305 (`@noble/ciphers`) using the QR secret, on both the app and
the website. The website must put the secret after `#` in the QR link.

**Done when.** The server log shows only ciphertext; a wrong secret can't connect.

**Estimate.** 2–3 h app, 2–3 h website.

---

## 8. Relay for strict networks

**Status: ready, needs credentials.** Set `TURN_URLS`, `TURN_USERNAME` and
`TURN_CREDENTIAL` on Render (a free Metered account works). The server sends
them in `room_created` / `room_joined` and the app uses them. The website must
use them too.

**Problem.** No TURN relay, so devices on separate strict networks often can't
connect. Render does not allow the UDP ports a relay needs.

**Options.**
- **Quick:** use a free public TURN service (e.g. Metered Open Relay) in the
  app's and website's ICE server list. 1 h.
- **Own relay:** restore the TURN code from git (commit `1b26538`) and run it
  on a VPS with UDP open. 2–3 h, plus a VPS.

**Done when.** Phone on mobile data and laptop on college WiFi connect and transfer.

---

## 9. Resume interrupted transfers

**Approach.** Number the pieces; the receiver reports the last piece it has;
the sender continues from there after a reconnect.

**Estimate.** 4–6 h, both sides.

---

## 10. Error codes instead of English text

**Status: done.** Every server error carries a `code` (listed in `PROTOCOL.md`).
The app picks its error screen from the code, and still reads the message for
older servers that send none.

**Problem.** The app decides which error to show by searching the server's
English message. Changing the wording breaks it.

**Approach.** Server adds a `code` field (`room_not_found`, `room_full`, …).

**Estimate.** 1 h.

---

## 11. App icon and splash

**Status: done** in `f310e5e`. A white ghost with two linked eyes on `#2563eb`.

Replace the Expo default images in `assets/images/`. 30 min.

---

## 12. Tests

**Status: done.** Server: `server/main_test.go` (incl. the WebAssembly prover).
App: Jest, `npm test` (75 tests: QR parsing, chunking, receiving, picking,
error mapping, speed, location, challenge).

- Restore the 40 server tests from git (commit `9f1d82c`, `server/main_test.go`) and trim them to the current server: 30 min.
- App unit tests for QR parsing, file chunking and error mapping: 3–4 h.

---

## 13. iPhone app

Needs a Mac (or a paid cloud build service) and an Apple developer account.
The code is mostly shared; camera, file and background permissions differ.
1–2 days.
