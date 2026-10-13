import Constants from "expo-constants";

// Where the Go signaling server lives.
//
// In development the phone must reach your laptop. Expo already knows the
// laptop's address (that is how it serves the app), so we reuse that host and
// swap the port to 8080. Override it any time with an env var:
//   EXPO_PUBLIC_SIGNALING_URL=ws://192.168.1.5:8080/ws npx expo start
function laptopHost(): string | null {
  const hostUri = Constants.expoConfig?.hostUri;
  if (!hostUri) return null;
  return hostUri.split(":")[0];
}

function defaultUrl(): string {
  const host = laptopHost();
  return host ? `ws://${host}:8080/ws` : "ws://localhost:8080/ws";
}

export const SIGNALING_URL = process.env.EXPO_PUBLIC_SIGNALING_URL ?? defaultUrl();
