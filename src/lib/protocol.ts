import type { ErrorCode } from "./errors";

// The message shape the Go server uses. Both the web app and this app must
// match it exactly, field names included.
export type Envelope = {
  type: string;
  roomId: string;
  senderId: string;
  payload?: unknown;
};

export type ServerErrorPayload = { message?: string };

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

// The server reports failures as English sentences. Turn them into the codes
// our error screen understands.
export function mapServerError(message: string | undefined): ErrorCode {
  const text = (message ?? "").toLowerCase();
  if (text.includes("does not exist") || text.includes("expired")) return "qr_expired";
  if (text.includes("full")) return "room_full";
  if (text.includes("geofence") || text.includes("zk")) return "not_in_area";
  if (text.includes("disconnected")) return "no_connection";
  return "no_connection";
}
