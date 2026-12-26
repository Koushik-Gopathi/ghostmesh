import { useSyncExternalStore } from "react";

import { SIGNALING_URL } from "./config";
import type { ErrorCode } from "./errors";
import { answerChallenge, type Challenge } from "./challenge";
import { readLocation } from "./location";
import { mapServerError, type Envelope, type IceServer, type ServerErrorPayload } from "./protocol";
import { proveInWebView } from "./prover";

export type { IceServer };

// The one WebSocket to the Go server. It lives here, outside any screen,
// because screens come and go while the connection must stay open.

export type SignalingStatus = "idle" | "connecting" | "joining" | "proving" | "joined" | "failed";

type State = {
  status: SignalingStatus;
  error: ErrorCode | null;
};

type SignalHandler = (message: Envelope) => void;


// The server replies `room_joined` when it lets us in. Older copies of the
// server stay silent on success and only answer when something is wrong, so
// keep this fallback: no error after this long also counts as joined.
const JOIN_GRACE_MS = 1500;
const CONNECT_TIMEOUT_MS = 8000;

const myId = `mobile_${Math.random().toString(36).slice(2, 10)}`;

let state: State = { status: "idle", error: null };
let socket: WebSocket | null = null;
let roomId: string | null = null;
let timer: ReturnType<typeof setTimeout> | null = null;
// STUN/TURN servers the Go server handed us, with a temporary relay password.
let iceServers: IceServer[] | null = null;

/** The facts behind the last failure, shown on the error screen to help find the cause. */
export type FailureDetail = { room: string | null; server: string; reason: string };
let lastFailure: FailureDetail | null = null;

const listeners = new Set<() => void>();
const signalHandlers = new Set<SignalHandler>();

function setState(next: State) {
  state = next;
  for (const listener of listeners) listener();
}

function clearTimer() {
  if (timer) clearTimeout(timer);
  timer = null;
}

function fail(error: ErrorCode, reason: string) {
  lastFailure = { room: roomId, server: SIGNALING_URL, reason };
  clearTimer();
  socket?.close();
  socket = null;
  setState({ status: "failed", error });
}

function send(envelope: Envelope) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return false;
  socket.send(JSON.stringify(envelope));
  return true;
}

function handleMessage(raw: string) {
  let message: Envelope;
  try {
    message = JSON.parse(raw) as Envelope;
  } catch {
    return; // not JSON: ignore
  }

  if (message.type === "error") {
    const payload = message.payload as ServerErrorPayload | undefined;
    fail(mapServerError(payload), payload?.message ?? "The server refused, without a reason");
    return;
  }

  // The room only opens inside an area: read GPS, make a zero-knowledge proof
  // on this phone, and send only the proof. The position never leaves the phone.
  if (message.type === "challenge") {
    clearTimer(); // proving takes a few seconds; this is not "silently joined"
    setState({ status: "proving", error: null });
    const ws = socket;
    answerChallenge((message.payload ?? {}) as Challenge, { readLocation, prove: proveInWebView }).then((answer) => {
      if (socket !== ws || state.status !== "proving") return; // left or failed meanwhile
      if (!answer.ok) {
        fail(answer.error, `Location proof not made (${answer.error})`);
        return;
      }
      send({ type: "proof", roomId: roomId ?? "", senderId: myId, payload: { proof: answer.proof } });
    }).catch(() => {
      if (socket === ws && state.status === "proving") fail("prover_failed", "The location proof failed unexpectedly");
    });
    return;
  }

  // The server confirms we are in the room. No need to wait for the timer.
  if (message.type === "room_joined") {
    const payload = message.payload as { iceServers?: IceServer[] } | undefined;
    if (Array.isArray(payload?.iceServers) && payload.iceServers.length > 0) iceServers = payload.iceServers;
    clearTimer();
    if (state.status === "joining" || state.status === "proving") setState({ status: "joined", error: null });
    return;
  }

  // The laptop closed its tab or lost its connection.
  if (message.type === "peer_left" || message.type === "room_expired") {
    fail("no_connection", message.type === "peer_left" ? "The laptop disconnected" : "The room expired");
    return;
  }

  if (message.type === "offer" || message.type === "answer" || message.type === "ice_candidate") {
    for (const handler of signalHandlers) handler(message);
  }
}

/** Open the socket and ask to enter a room. Watch the result with useSignaling(). */
export function joinRoom(room: string) {
  disconnect();
  roomId = room;
  iceServers = null;
  lastFailure = null;
  setState({ status: "connecting", error: null });

  const ws = new WebSocket(SIGNALING_URL);
  socket = ws;

  timer = setTimeout(() => {
    if (state.status === "connecting") fail("no_connection", "The server did not answer in time");
  }, CONNECT_TIMEOUT_MS);

  ws.onopen = () => {
    if (socket !== ws) return;
    clearTimer();
    setState({ status: "joining", error: null });
    // No proof up front: a room with an area answers with a challenge.
    send({ type: "join_room", roomId: room, senderId: myId });

    timer = setTimeout(() => {
      if (socket === ws && state.status === "joining") setState({ status: "joined", error: null });
    }, JOIN_GRACE_MS);
  };

  ws.onmessage = (event) => {
    if (socket !== ws) return;
    if (typeof event.data === "string") handleMessage(event.data);
  };

  ws.onerror = () => {
    if (socket !== ws) return;
    if (state.status === "connecting" || state.status === "joining" || state.status === "proving") fail("no_connection", "Could not reach the server");
  };

  ws.onclose = () => {
    if (socket !== ws) return;
    socket = null;
    clearTimer();
    // Closing after we were in the room means the server or network went away.
    if (state.status !== "failed") {
      lastFailure = { room: roomId, server: SIGNALING_URL, reason: "The connection to the server closed" };
      setState({ status: "failed", error: "no_connection" });
    }
  };
}

/** Send an offer, answer or ICE candidate to the other device through the server. */
export function sendSignal(type: "offer" | "answer" | "ice_candidate", payload: unknown) {
  if (!roomId) return false;
  return send({ type, roomId, senderId: myId, payload });
}

/** Listen for the other device's offer, answer and ICE candidates. Returns an unsubscribe function. */
export function onSignal(handler: SignalHandler) {
  signalHandlers.add(handler);
  return () => {
    signalHandlers.delete(handler);
  };
}

/** What went wrong last time, or null. Kept until the next join attempt. */
export function getLastFailure(): FailureDetail | null {
  return lastFailure;
}

/** The relay servers for this room, or null to use the app's default STUN server. */
export function getIceServers(): IceServer[] | null {
  return iceServers;
}

/** Leave the room and close the socket. Safe to call any time. */
export function disconnect() {
  clearTimer();
  const ws = socket;
  socket = null;
  roomId = null;
  ws?.close();
  if (state.status !== "idle") setState({ status: "idle", error: null });
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Run a function whenever the connection status changes. Returns an unsubscribe function. */
export function onSignalingChange(listener: () => void) {
  return subscribe(listener);
}

/** The connection status right now, outside React. */
export function getSignalingStatus(): SignalingStatus {
  return state.status;
}

function getState() {
  return state;
}

/** React hook: re-renders the screen whenever the connection status changes. */
export function useSignaling(): State {
  return useSyncExternalStore(subscribe, getState, getState);
}
