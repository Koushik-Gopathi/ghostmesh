import type { ErrorCode } from "./errors";

// The message shape the Go server uses. Both the web app and this app must
// match it exactly, field names included.
export type Envelope = {
  type: string;
  roomId: string;
  senderId: string;
  payload?: unknown;
};

/** The payload of a server "error" message. `code` is missing on older servers. */
export type ServerErrorPayload = { code?: string; message?: string };

// A placeholder location proof.
// TODO(level 3): replace with a real Groth16 proof made on this phone.
// The server currently only checks that publicSignals[0] === "1", so this
// is a stand-in for the shape, not real security.
export function devLocationProof() {
  return {
    proof: {
      pi_a: ["0", "0", "1"],
      pi_b: [
        ["0", "0"],
        ["0", "0"],
        ["1", "0"],
      ],
      pi_c: ["0", "0", "1"],
    },
    publicSignals: ["1"],
  };
}

// The server's error code, mapped to the screen the app shows.
const SERVER_CODES: Record<string, ErrorCode> = {
  room_not_found: "qr_expired",
  room_full: "room_full",
  outside_area: "not_in_area",
  proof_invalid: "not_in_area",
  proof_required: "proof_required",
  challenge_expired: "qr_expired",
};

// Decide which error screen to show. Use the server's code; fall back to
// reading the English message only for older servers that send no code.
export function mapServerError(payload: ServerErrorPayload | undefined): ErrorCode {
  const code = payload?.code;
  if (code) return SERVER_CODES[code] ?? "no_connection";

  const text = (payload?.message ?? "").toLowerCase();
  if (text.includes("does not exist") || text.includes("expired")) return "qr_expired";
  if (text.includes("full")) return "room_full";
  if (text.includes("geofence") || text.includes("zk")) return "not_in_area";
  return "no_connection";
}

/** One STUN or TURN server, in the shape WebRTC expects. */
export type IceServer = { urls: string[] | string; username?: string; credential?: string };

// The public STUN servers always stay: they find each device's public address.
// The server's relay (TURN) is added on top, for networks that block a direct link.
export function iceServersToUse(fromServer: IceServer[] | null, publicStun: IceServer[]): IceServer[] {
  return [...publicStun, ...(fromServer ?? [])];
}
