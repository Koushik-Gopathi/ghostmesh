import { PermissionsAndroid, Platform } from "react-native";

import { KeepAliveNative } from "../../modules/keep-alive";
import { getSignalingStatus, onSignalingChange, type SignalingStatus } from "./signaling";

// While a room is open, Android shows a "GhostMesh is keeping your room open"
// notification (a foreground service). Without it, phones like Vivo freeze
// GhostMesh seconds after it leaves the screen, for example while the file
// picker is open, and the link to the laptop drops.

const ROOM_OPEN: SignalingStatus[] = ["connecting", "joining", "proving", "joined"];

let running = false;
let askedForNotifications = false;

async function askForNotifications() {
  if (askedForNotifications || Platform.OS !== "android" || Number(Platform.Version) < 33) return;
  askedForNotifications = true;
  // Android 13+ hides the notification without this. The service still runs.
  await PermissionsAndroid.request("android.permission.POST_NOTIFICATIONS").catch(() => undefined);
}

function update() {
  if (!KeepAliveNative) return; // tests, Expo Go, iPhone
  const open = ROOM_OPEN.includes(getSignalingStatus());
  if (open && !running) {
    running = true;
    askForNotifications().finally(() => {
      if (running) KeepAliveNative?.start("GhostMesh", "Keeping your room open");
    });
  } else if (!open && running) {
    running = false;
    KeepAliveNative.stop();
  }
}

/** Start following the connection. Call once, when the app starts. */
export function startKeepAlive() {
  update();
  return onSignalingChange(update);
}
