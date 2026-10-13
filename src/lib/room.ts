import { clearOutbox } from "./outbox";
import { stopPeer } from "./peer";
import { endSession } from "./session";
import { disconnect } from "./signaling";
import { clearTransfers } from "./transfer";

// Leaving a room means: close the direct link, close the socket to the server,
// delete received files, and forget the secret and any picked files.
// Call this instead of doing any one of those alone.
export function leaveRoom() {
  stopPeer();
  disconnect();
  clearTransfers();
  clearOutbox();
  endSession();
}
