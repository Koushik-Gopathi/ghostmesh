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
  | "proof_required"
  | "location_denied"
  | "location_blocked"
  | "location_mocked"
  | "location_inaccurate"
  | "location_unavailable"
  | "prover_failed";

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
  location_denied: {
    icon: "📍",
    title: "Location needed",
    message: "This room only opens inside a set area. GhostMesh checks your location on the phone and sends only a proof, never where you are.",
    retryLabel: "Try again",
  },
  location_blocked: {
    icon: "📍",
    title: "Location is blocked",
    message: "Turn on location for GhostMesh in your phone's Settings, then scan again. Your position never leaves the phone.",
  },
  location_mocked: {
    icon: "🛰️",
    title: "Fake GPS detected",
    message: "Your phone says this position comes from a mock-location app. Turn it off and try again.",
    retryLabel: "Try again",
  },
  location_inaccurate: {
    icon: "📡",
    title: "Location too rough",
    message: "GPS can't place you precisely enough. Move near a window or outside and try again.",
    retryLabel: "Try again",
  },
  location_unavailable: {
    icon: "📡",
    title: "Can't get your location",
    message: "Turn on Location in your phone's quick settings and try again.",
    retryLabel: "Try again",
  },
  prover_failed: {
    icon: "🧮",
    title: "Couldn't check your location",
    message: "The location proof didn't start on this phone. Close GhostMesh fully, open it again and scan once more.",
    retryLabel: "Try again",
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
