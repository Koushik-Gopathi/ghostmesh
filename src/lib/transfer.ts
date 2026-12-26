import { Directory, File, FileMode, Paths, type FileHandle } from "expo-file-system";
import { useSyncExternalStore } from "react";

import type { OutgoingFile } from "./outbox";
import { getChannel, onChannelMessage } from "./peer";

// Moving files over the open WebRTC channel.
//
// The wire format (the website must speak the same one):
//   1. text    {"type":"file-meta","id":"…","name":"notes.pdf","size":4404019,"mimeType":"application/pdf"}
//   2. binary  the file's bytes, in pieces of 16 KB
//   3. text    {"type":"file-end","id":"…"}
//
// Why 16 KB pieces: a data channel has a message size limit, and 16 KB is the
// size every browser and phone agrees on.

const CHUNK_BYTES = 16 * 1024;
// Backpressure: if the channel's waiting line grows past HIGH, stop reading the
// file until it drains to LOW. Without this a big file fills up memory.
const BUFFER_HIGH = 1024 * 1024;
const BUFFER_LOW = 256 * 1024;
const RECEIVED_FOLDER = "ghostmesh-received";

// ---- sending --------------------------------------------------------------

export type SendState = {
  status: "idle" | "sending" | "done" | "failed" | "cancelled";
  currentName: string | null;
  sentBytes: number;
  totalBytes: number;
  /** When this transfer started (ms since epoch), for speed and time left. */
  startedAt: number | null;
};

const IDLE_SEND: SendState = { status: "idle", currentName: null, sentBytes: 0, totalBytes: 0, startedAt: null };

let sendState: SendState = IDLE_SEND;
let cancelRequested = false;
const sendListeners = new Set<() => void>();

function setSendState(next: SendState) {
  sendState = next;
  for (const listener of sendListeners) listener();
}

function pause(ms: number) {
  return new Promise<void>((resolve) => setTimeout(resolve, ms));
}

async function waitForRoom(channel: NonNullable<ReturnType<typeof getChannel>>) {
  while (channel.bufferedAmount > BUFFER_LOW) {
    if (cancelRequested || channel.readyState !== "open") return;
    await pause(20);
  }
}

/** Send the picked files to the laptop, one after another. */
export async function sendFiles(files: OutgoingFile[]) {
  if (sendState.status === "sending") return;

  const channel = getChannel();
  const totalBytes = files.reduce((sum, file) => sum + file.bytes, 0);
  if (!channel) {
    setSendState({ startedAt: null, status: "failed", currentName: null, sentBytes: 0, totalBytes });
    return;
  }

  cancelRequested = false;
  let sentBytes = 0;
  const startedAt = Date.now();
  setSendState({ startedAt, status: "sending", currentName: files[0]?.name ?? null, sentBytes, totalBytes });

  try {
    for (const [index, file] of files.entries()) {
      const id = `${Date.now()}-${index}`;
      setSendState({ startedAt, status: "sending", currentName: file.name, sentBytes, totalBytes });

      const handle = new File(file.uri).open(FileMode.ReadOnly);
      try {
        // Announce the real size on disk, not what the picker reported: some
        // sources report 0, and a receiver told "0 bytes" would treat the file
        // as finished before any data arrives.
        const size = handle.size ?? file.bytes;
        channel.send(JSON.stringify({ type: "file-meta", id, name: file.name, size, mimeType: file.mimeType }));
        let offset = 0;
        let sinceUpdate = 0;
        while (offset < size) {
          if (cancelRequested) {
            channel.send(JSON.stringify({ type: "file-cancel", id }));
            setSendState({ startedAt, status: "cancelled", currentName: file.name, sentBytes, totalBytes });
            return;
          }
          if (channel.readyState !== "open") throw new Error("channel closed");

          const chunk = handle.readBytes(Math.min(CHUNK_BYTES, size - offset));
          if (chunk.length === 0) break;

          channel.send(chunk);
          offset += chunk.length;
          sentBytes += chunk.length;
          sinceUpdate += chunk.length;

          if (channel.bufferedAmount > BUFFER_HIGH) await waitForRoom(channel);

          // Update the screen about every 256 KB, and let the UI breathe.
          if (sinceUpdate >= 256 * 1024) {
            sinceUpdate = 0;
            setSendState({ startedAt, status: "sending", currentName: file.name, sentBytes, totalBytes });
            await pause(0);
          }
        }
      } finally {
        handle.close();
      }

      channel.send(JSON.stringify({ type: "file-end", id }));
    }

    // Wait for the last pieces to actually leave the phone.
    await waitForRoom(channel);
    setSendState({ startedAt, status: "done", currentName: null, sentBytes: totalBytes, totalBytes });
  } catch {
    setSendState({ startedAt, status: "failed", currentName: sendState.currentName, sentBytes, totalBytes });
  }
}

export function cancelSend() {
  if (sendState.status === "sending") cancelRequested = true;
}

export function resetSend() {
  cancelRequested = false;
  if (sendState.status !== "idle") setSendState(IDLE_SEND);
}

/** The current send progress, for code outside React. Screens use useSendState(). */
export function getSendState(): SendState {
  return sendState;
}

export function useSendState(): SendState {
  return useSyncExternalStore(
    (listener) => {
      sendListeners.add(listener);
      return () => {
        sendListeners.delete(listener);
      };
    },
    () => sendState,
    () => sendState,
  );
}

// ---- receiving ------------------------------------------------------------

export type ReceivedFile = {
  id: string;
  name: string;
  bytes: number;
  receivedBytes: number;
  mimeType: string | null;
  uri: string;
  complete: boolean;
};

type Incoming = { entry: ReceivedFile; handle: FileHandle };

let received: ReceivedFile[] = [];
let incoming: Incoming | null = null;
let stopReceiving: (() => void) | null = null;
const receiveListeners = new Set<() => void>();

function setReceived(next: ReceivedFile[]) {
  received = next;
  for (const listener of receiveListeners) listener();
}

function updateEntry(entry: ReceivedFile) {
  setReceived(received.map((file) => (file.id === entry.id ? entry : file)));
}

function receivedFolder() {
  const folder = new Directory(Paths.cache, RECEIVED_FOLDER);
  if (!folder.exists) folder.create({ intermediates: true });
  return folder;
}

// A file name from the network must never be allowed to escape our folder.
function safeName(name: string) {
  const cleaned = name.replace(/[\\/:*?"<>|\u0000-\u001f]/g, "_").replace(/^\.+/, "").trim();
  return cleaned.slice(-120) || "file";
}

function finishIncoming() {
  if (!incoming) return;
  const { entry, handle } = incoming;
  incoming = null;
  try {
    handle.close();
  } catch {
    // already closed
  }
  updateEntry({ ...entry, complete: true });
}

function startIncoming(meta: Record<string, unknown>) {
  finishIncoming();

  const rawName = meta.name ?? meta.fileName ?? meta.filename;
  const rawSize = meta.size ?? meta.fileSize ?? meta.totalSize;
  if (typeof rawName !== "string" || typeof rawSize !== "number") return;

  const id = typeof meta.id === "string" ? meta.id : `${Date.now()}`;
  const file = new File(receivedFolder(), `${Date.now()}-${safeName(rawName)}`);
  file.create({ overwrite: true });

  const entry: ReceivedFile = {
    id,
    name: rawName,
    bytes: rawSize,
    receivedBytes: 0,
    mimeType: typeof meta.mimeType === "string" ? meta.mimeType : typeof meta.type === "string" && meta.type.includes("/") ? meta.type : null,
    uri: file.uri,
    complete: rawSize === 0,
  };
  setReceived([...received, entry]);
  if (rawSize === 0) return;

  incoming = { entry, handle: file.open(FileMode.WriteOnly) };
}

function handleText(text: string) {
  let message: Record<string, unknown>;
  try {
    message = JSON.parse(text) as Record<string, unknown>;
  } catch {
    return;
  }
  if (message === null || typeof message !== "object") return;

  const kind = typeof message.type === "string" ? message.type.toLowerCase() : "";
  if (/end|done|complete|eof/.test(kind)) {
    finishIncoming();
    return;
  }
  // Anything that names a file and gives its size starts a new file.
  startIncoming(message);
}

function handleBinary(data: ArrayBuffer) {
  if (!incoming) return;
  const bytes = new Uint8Array(data);
  incoming.handle.writeBytes(bytes);
  incoming.entry = { ...incoming.entry, receivedBytes: incoming.entry.receivedBytes + bytes.length };

  // Some websites send no "end" message, so finish when all bytes are here.
  if (incoming.entry.receivedBytes >= incoming.entry.bytes) {
    finishIncoming();
    return;
  }
  updateEntry(incoming.entry);
}

/** Begin listening for files from the laptop. Call when the channel opens. */
export function startReceiving() {
  if (stopReceiving) return;
  stopReceiving = onChannelMessage((data) => {
    try {
      if (typeof data === "string") handleText(data);
      else handleBinary(data);
    } catch {
      // A broken file must not take the whole connection down.
      incoming = null;
    }
  });
}

/** Stop listening and delete everything received. Called when the room closes. */
export function clearTransfers() {
  stopReceiving?.();
  stopReceiving = null;
  try {
    incoming?.handle.close();
  } catch {
    // already closed
  }
  incoming = null;
  resetSend();
  if (received.length > 0) setReceived([]);
  try {
    const folder = new Directory(Paths.cache, RECEIVED_FOLDER);
    if (folder.exists) folder.delete();
  } catch {
    // nothing to delete
  }
}

/** Files received so far, for code outside React. Screens use useReceivedFiles(). */
export function getReceivedFiles(): ReceivedFile[] {
  return received;
}

export function useReceivedFiles(): ReceivedFile[] {
  return useSyncExternalStore(
    (listener) => {
      receiveListeners.add(listener);
      return () => {
        receiveListeners.delete(listener);
      };
    },
    () => received,
    () => received,
  );
}
