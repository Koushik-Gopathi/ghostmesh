// Reads the text inside a scanned QR and pulls out the room.
//
// The format we want long-term (the shared contract with the web app):
//   https://ghostmesh.app/r/<roomId>#k=<secret>
// The secret sits after "#" so a browser never sends it to the server.
//
// TODO(contract): the web app's exact QR text is not agreed yet, so for now
// this also accepts the other shapes it is likely to produce (see below).
// Once the format is final, delete the extra shapes and keep only one.

export type RoomLink = {
  roomId: string;
  /** null when the QR carries no secret. Signaling cannot be sealed without one. */
  secret: string | null;
};

const ROOM_ID = /^[A-Za-z0-9_-]{4,64}$/;
const SECRET = /^[A-Za-z0-9_\-+/=]{8,}$/;

function clean(roomId: unknown, secret: unknown): RoomLink | null {
  if (typeof roomId !== "string" || !ROOM_ID.test(roomId)) return null;
  const key = typeof secret === "string" && SECRET.test(secret) ? secret : null;
  return { roomId, secret: key };
}

// Shape 1: JSON, e.g. {"roomId":"abc123","secret":"..."}
function fromJson(data: string): RoomLink | null {
  if (!data.startsWith("{")) return null;
  try {
    const value = JSON.parse(data) as Record<string, unknown>;
    return clean(value.roomId ?? value.room ?? value.id, value.secret ?? value.key ?? value.k);
  } catch {
    return null;
  }
}

// Shape 2: a link, e.g. https://site/r/abc123#k=...  or  http://host:5173/join?room=abc123
// Parsed by hand: React Native's `new URL()` cannot reliably read .hash or .pathname.
function fromLink(data: string): RoomLink | null {
  if (!/^https?:\/\//i.test(data)) return null;

  const param = (name: string) => new RegExp(`[?&#]${name}=([^&#]+)`).exec(data)?.[1];
  const fromPath = /\/(?:r|room|rooms|join)\/([A-Za-z0-9_-]+)/.exec(data)?.[1];

  const roomId = fromPath ?? param("roomId") ?? param("room") ?? param("id");
  const secret = param("k") ?? param("key") ?? param("secret");
  return clean(roomId, secret && decodeURIComponent(secret));
}

// Shape 3: just the room ID, e.g. abc123
function fromPlainId(data: string): RoomLink | null {
  return clean(data, null);
}

export function parseRoomLink(raw: string): RoomLink | null {
  const data = raw.trim();
  return fromJson(data) ?? fromLink(data) ?? fromPlainId(data);
}
