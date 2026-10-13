import { useSyncExternalStore } from "react";
import type { ErrorCode } from "./errors";
import type { Envelope } from "./protocol";
import { getIceServers, onSignal, sendSignal, type IceServer } from "./signaling";

// The direct phone ↔ laptop link (WebRTC).
//
// The Go server only introduces the two devices. This file does the rest:
//   1. receive the laptop's offer through the server
//   2. reply with an answer
//   3. swap ICE candidates (addresses to try)
//   4. a data channel opens, and from then on the server is not involved
//
// It lives outside the screens, like the WebSocket, so it survives navigation.

export type PeerStatus = "idle" | "waiting" | "connecting" | "open" | "failed";

type State = {
  status: PeerStatus;
  error: ErrorCode | null;
};

type Description = { type: "offer" | "answer"; sdp: string };
type Candidate = { candidate: string; sdpMid?: string | null; sdpMLineIndex?: number | null };
type MessageHandler = (data: string | ArrayBuffer) => void;

// react-native-webrtc ships incomplete TypeScript types (its event methods are
// missing), so these describe just the parts this file uses. They match the
// browser's WebRTC API, which the library copies on purpose.
export interface DataChannel {
  binaryType: string;
  readonly readyState: string;
  readonly bufferedAmount: number;
  send(data: string | ArrayBuffer | ArrayBufferView): void;
  close(): void;
  addEventListener(type: "open" | "close", listener: () => void): void;
  addEventListener(type: "message", listener: (event: { data: unknown }) => void): void;
}

interface IceCandidate {
  toJSON(): Candidate;
}

interface PeerConnection {
  readonly signalingState: string;
  readonly connectionState: string;
  createOffer(): Promise<Description>;
  createAnswer(): Promise<Description>;
  setLocalDescription(description: Description): Promise<void>;
  setRemoteDescription(description: unknown): Promise<void>;
  addIceCandidate(candidate: unknown): Promise<void>;
  createDataChannel(label: string): DataChannel;
  close(): void;
  addEventListener(type: "icecandidate", listener: (event: { candidate: IceCandidate | null }) => void): void;
  addEventListener(type: "datachannel", listener: (event: { channel: DataChannel }) => void): void;
  addEventListener(type: "connectionstatechange", listener: () => void): void;
}

type WebRTC = {
  RTCPeerConnection: new (config: { iceServers: IceServer[] }) => PeerConnection;
  RTCSessionDescription: new (description: Description) => unknown;
  RTCIceCandidate: new (candidate: Candidate) => unknown;
};

// Used only when the Go server sends no list of its own (its relay is off).
// STUN tells each device its public address, but cannot relay, so very strict
// networks (some college or office WiFi) will block the link without TURN.
const FALLBACK_ICE_SERVERS: IceServer[] = [
  { urls: "stun:stun.l.google.com:19302" },
  { urls: "stun:stun1.l.google.com:19302" },
];

// Normally the laptop sends the offer. If none arrives in this time, the phone
// makes the offer itself, so the link works whichever side the website expects.
const OFFER_WAIT_MS = 4000;
const CONNECT_TIMEOUT_MS = 30000;

let state: State = { status: "idle", error: null };
let pc: PeerConnection | null = null;
let channel: DataChannel | null = null;
let webrtc: WebRTC | null = null;
let remoteDescriptionSet = false;
let pendingCandidates: Candidate[] = [];
let stopListening: (() => void) | null = null;
let offerTimer: ReturnType<typeof setTimeout> | null = null;
let connectTimer: ReturnType<typeof setTimeout> | null = null;
let generation = 0; // bumped on every stop, so late async work can tell it is stale
let work: Promise<void> = Promise.resolve(); // signals are handled one at a time, in order

const listeners = new Set<() => void>();
const messageHandlers = new Set<MessageHandler>();

function setState(next: State) {
  state = next;
  for (const listener of listeners) listener();
}

// react-native-webrtc is native code. It exists in a development build but not
// in Expo Go, so load it carefully instead of crashing the whole app.
function loadWebRTC(): WebRTC | null {
  try {
    // eslint-disable-next-line @typescript-eslint/no-require-imports
    return require("react-native-webrtc") as unknown as WebRTC;
  } catch {
    return null;
  }
}

function clearTimers() {
  if (offerTimer) clearTimeout(offerTimer);
  if (connectTimer) clearTimeout(connectTimer);
  offerTimer = null;
  connectTimer = null;
}

function fail(error: ErrorCode) {
  if (state.status === "failed") return;
  teardown();
  setState({ status: "failed", error });
}

// ---- reading what the other side sent -------------------------------------
// Websites wrap these in slightly different ways, so accept the common ones:
//   { type, sdp }  ·  { sdp: { type, sdp } }  ·  { offer: {...} }  ·  a JSON string

function asRecord(value: unknown): Record<string, unknown> | null {
  if (typeof value === "string") {
    try {
      return asRecord(JSON.parse(value));
    } catch {
      return null;
    }
  }
  return value !== null && typeof value === "object" ? (value as Record<string, unknown>) : null;
}

function readDescription(payload: unknown, expected: "offer" | "answer"): Description | null {
  const record = asRecord(payload);
  if (!record) return null;

  const nested = [record.sdp, record.offer, record.answer, record.description].find(
    (value) => value !== null && typeof value === "object",
  );
  if (nested) return readDescription(nested, expected);

  if (typeof record.sdp !== "string") return null;
  const type = record.type === "offer" || record.type === "answer" ? record.type : expected;
  return { type, sdp: record.sdp };
}

function readCandidate(payload: unknown): Candidate | null {
  const record = asRecord(payload);
  if (!record) return null;
  if (record.candidate !== null && typeof record.candidate === "object") return readCandidate(record.candidate);
  if (typeof record.candidate !== "string" || record.candidate === "") return null;
  return {
    candidate: record.candidate,
    sdpMid: typeof record.sdpMid === "string" ? record.sdpMid : null,
    sdpMLineIndex: typeof record.sdpMLineIndex === "number" ? record.sdpMLineIndex : null,
  };
}

// ---- the data channel -----------------------------------------------------

function attachChannel(next: DataChannel) {
  channel = next;
  next.binaryType = "arraybuffer";

  const opened = () => {
    if (channel !== next) return;
    clearTimers();
    setState({ status: "open", error: null });
  };

  next.addEventListener("open", opened);
  next.addEventListener("close", () => {
    if (channel === next && state.status === "open") fail("no_connection");
  });
  next.addEventListener("message", (event) => {
    if (channel !== next) return;
    const data = event.data;
    if (typeof data === "string" || data instanceof ArrayBuffer) {
      for (const handler of messageHandlers) handler(data);
    }
  });

  if (next.readyState === "open") opened();
}

// ---- the connection -------------------------------------------------------

function createConnection(lib: WebRTC) {
  // Prefer the server's own STUN + TURN relay. The TURN entry carries a
  // temporary password, and lets the link work even on strict networks.
  const connection = new lib.RTCPeerConnection({ iceServers: getIceServers() ?? FALLBACK_ICE_SERVERS });
  pc = connection;
  remoteDescriptionSet = false;
  pendingCandidates = [];

  // Every address this phone finds gets sent to the laptop through the server.
  connection.addEventListener("icecandidate", (event) => {
    if (pc === connection && event.candidate) sendSignal("ice_candidate", event.candidate.toJSON());
  });

  // The laptop opened a channel: take it.
  connection.addEventListener("datachannel", (event) => {
    if (pc === connection) attachChannel(event.channel);
  });

  connection.addEventListener("connectionstatechange", () => {
    if (pc !== connection) return;
    if (connection.connectionState === "failed") fail("no_connection");
  });

  return connection;
}

async function flushCandidates(lib: WebRTC, connection: PeerConnection) {
  const queued = pendingCandidates;
  pendingCandidates = [];
  for (const candidate of queued) {
    try {
      await connection.addIceCandidate(new lib.RTCIceCandidate(candidate));
    } catch {
      // One bad address is fine. The others can still work.
    }
  }
}

async function acceptOffer(lib: WebRTC, offer: Description) {
  // We already made our own offer and theirs arrived too: drop ours, take theirs.
  let connection = pc;
  if (!connection || connection.signalingState === "have-local-offer") {
    pc?.close();
    channel = null;
    connection = createConnection(lib);
  }

  if (offerTimer) clearTimeout(offerTimer);
  offerTimer = null;
  setState({ status: "connecting", error: null });

  await connection.setRemoteDescription(new lib.RTCSessionDescription(offer));
  remoteDescriptionSet = true;
  await flushCandidates(lib, connection);

  const answer = await connection.createAnswer();
  await connection.setLocalDescription(answer);
  sendSignal("answer", { type: "answer", sdp: answer.sdp });
}

async function acceptAnswer(lib: WebRTC, answer: Description) {
  const connection = pc;
  if (!connection || connection.signalingState !== "have-local-offer") return;
  await connection.setRemoteDescription(new lib.RTCSessionDescription(answer));
  remoteDescriptionSet = true;
  await flushCandidates(lib, connection);
}

async function acceptCandidate(lib: WebRTC, candidate: Candidate) {
  const connection = pc;
  if (!connection) return;
  // Addresses can arrive before the offer. Keep them until the offer is set.
  if (!remoteDescriptionSet) {
    pendingCandidates.push(candidate);
    return;
  }
  try {
    await connection.addIceCandidate(new lib.RTCIceCandidate(candidate));
  } catch {
    // ignore a single bad address
  }
}

async function makeOffer(lib: WebRTC) {
  const connection = pc;
  if (!connection || state.status !== "waiting") return;
  setState({ status: "connecting", error: null });

  // The channel must exist before the offer, or the offer asks for nothing.
  attachChannel(connection.createDataChannel("ghostmesh"));
  const offer = await connection.createOffer();
  await connection.setLocalDescription(offer);
  sendSignal("offer", { type: "offer", sdp: offer.sdp });
}

function handleSignal(lib: WebRTC, message: Envelope, startedIn: number) {
  work = work
    .then(async () => {
      if (startedIn !== generation) return;

      if (message.type === "offer") {
        const offer = readDescription(message.payload, "offer");
        if (offer) await acceptOffer(lib, offer);
      } else if (message.type === "answer") {
        const answer = readDescription(message.payload, "answer");
        if (answer) await acceptAnswer(lib, answer);
      } else if (message.type === "ice_candidate") {
        const candidate = readCandidate(message.payload);
        if (candidate) await acceptCandidate(lib, candidate);
      }
    })
    .catch(() => {
      if (startedIn === generation) fail("no_connection");
    });
}

function teardown() {
  generation += 1;
  clearTimers();
  stopListening?.();
  stopListening = null;
  const oldChannel = channel;
  const oldConnection = pc;
  channel = null;
  pc = null;
  remoteDescriptionSet = false;
  pendingCandidates = [];
  try {
    oldChannel?.close();
    oldConnection?.close();
  } catch {
    // already closed
  }
}

/** Begin the direct link. Call once the server has let us into the room. */
export function startPeer() {
  if (state.status === "waiting" || state.status === "connecting" || state.status === "open") return;

  teardown();
  webrtc = webrtc ?? loadWebRTC();
  const lib = webrtc;
  if (!lib) {
    setState({ status: "failed", error: "dev_build_required" });
    return;
  }

  const startedIn = generation;
  createConnection(lib);
  setState({ status: "waiting", error: null });

  stopListening = onSignal((message) => handleSignal(lib, message, startedIn));

  offerTimer = setTimeout(() => {
    if (startedIn !== generation) return;
    makeOffer(lib).catch(() => fail("no_connection"));
  }, OFFER_WAIT_MS);

  connectTimer = setTimeout(() => {
    if (startedIn === generation && state.status !== "open") fail("no_connection");
  }, CONNECT_TIMEOUT_MS);
}

/** Close the direct link. Safe to call any time. */
export function stopPeer() {
  teardown();
  if (state.status !== "idle") setState({ status: "idle", error: null });
}

/** The open channel, or null when not connected. */
export function getChannel(): DataChannel | null {
  return channel && channel.readyState === "open" ? channel : null;
}

/** Listen for data from the laptop. Returns an unsubscribe function. */
export function onChannelMessage(handler: MessageHandler) {
  messageHandlers.add(handler);
  return () => {
    messageHandlers.delete(handler);
  };
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

function getState() {
  return state;
}

/** React hook: re-renders when the direct link's status changes. */
export function usePeer(): State {
  return useSyncExternalStore(subscribe, getState, getState);
}
