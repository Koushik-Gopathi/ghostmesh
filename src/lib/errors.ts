// Every failure the user can see, in one place.
// Screens pass a code, the error screen shows the right words.

export type ErrorCode =
  | "no_connection"
  | "not_in_area"
  | "room_full"
  | "qr_expired"
  | "camera_blocked"
  | "transfer_failed"
  | "dev_build_required"
  | "proof_required";

type ErrorInfo = {
  icon: string;
  title: string;
  message: string;
  retryLabel?: string;
};

export const errorInfo: Record<ErrorCode, ErrorInfo> = {
  no_connection: {
    icon: "📡",
    title: "Couldn't connect",
    message: "Your phone and laptop couldn't reach each other. Check that both are online and try again.",
    retryLabel: "Try again",
  },
  not_in_area: {
    icon: "📍",
    title: "You're outside the area",
    message: "This room only works inside the area the laptop picked. Move closer and scan again.",
    retryLabel: "Scan again",
  },
  room_full: {
    icon: "🚪",
    title: "Room is full",
    message: "This room already has two devices. Ask the laptop to create a new room.",
  },
  qr_expired: {
    icon: "🔍",
    title: "Room not found",
    message: "The server has no room with this ID. The laptop may have closed it, or made it on a different server.",
    retryLabel: "Scan again",
  },
  camera_blocked: {
    icon: "📷",
    title: "Camera is blocked",
    message: "GhostMesh needs the camera to scan the QR code. Turn it on in your phone's Settings.",
  },
  dev_build_required: {
    icon: "🛠️",
    title: "Needs the development build",
    message: "Direct transfer uses native code that Expo Go doesn't include. Open GhostMesh from its own app icon instead.",
  },
  proof_required: {
    icon: "🔐",
    title: "Real location proof needed",
    message: "This server only accepts real location proofs, and this version of the app can't make them yet.",
  },
  transfer_failed: {
    icon: "⚠️",
    title: "Transfer stopped",
    message: "The connection dropped before the file finished. Nothing was saved.",
    retryLabel: "Try again",
  },
};

export function isErrorCode(value: string | undefined): value is ErrorCode {
  return value !== undefined && value in errorInfo;
}
