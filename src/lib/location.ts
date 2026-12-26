import * as Location from "expo-location";

// One GPS reading, checked before it is used for a location proof.
// The coordinates stay on the phone: only the proof made from them is sent.

export type LocationReading =
  | { ok: true; lat: number; lon: number; accuracy: number }
  | {
      ok: false;
      reason: "location_denied" | "location_blocked" | "location_mocked" | "location_inaccurate" | "location_unavailable";
    };

// GPS indoors is often 20–50 m off. Rougher than this can't say which building
// you're in, so it isn't trusted at all.
const MAX_ACCURACY_METERS = 100;

export async function readLocation(): Promise<LocationReading> {
  const permission = await Location.requestForegroundPermissionsAsync();
  if (!permission.granted) {
    return { ok: false, reason: permission.canAskAgain ? "location_denied" : "location_blocked" };
  }

  let position: Location.LocationObject;
  try {
    position = await Location.getCurrentPositionAsync({ accuracy: Location.Accuracy.High });
  } catch {
    return { ok: false, reason: "location_unavailable" };
  }

  // Android marks positions that come from a fake-GPS app.
  if (position.mocked) return { ok: false, reason: "location_mocked" };

  const accuracy = position.coords.accuracy;
  if (accuracy === null || accuracy > MAX_ACCURACY_METERS) return { ok: false, reason: "location_inaccurate" };

  return { ok: true, lat: position.coords.latitude, lon: position.coords.longitude, accuracy };
}
