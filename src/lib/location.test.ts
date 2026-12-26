// Tests for the location seam: one GPS reading becomes "use it" or "refuse it".
// expo-location is a fake shaped like its type definitions.

const mockLocation = {
  permission: { granted: true, canAskAgain: true },
  position: null as unknown,
  positionError: null as Error | null,
};

jest.mock("expo-location", () => ({
  Accuracy: { High: 4 },
  requestForegroundPermissionsAsync: async () => mockLocation.permission,
  getCurrentPositionAsync: async () => {
    if (mockLocation.positionError) throw mockLocation.positionError;
    return mockLocation.position;
  },
}));

import { readLocation } from "./location";

const position = (latitude: number, longitude: number, accuracy: number | null, mocked?: boolean) => ({
  coords: { latitude, longitude, accuracy, altitude: null, altitudeAccuracy: null, heading: null, speed: null },
  timestamp: 1,
  mocked,
});

beforeEach(() => {
  mockLocation.permission = { granted: true, canAskAgain: true };
  mockLocation.position = position(17.385044, 78.486001, 12);
  mockLocation.positionError = null;
});

describe("readLocation", () => {
  it("returns the position when everything is fine", async () => {
    expect(await readLocation()).toEqual({ ok: true, lat: 17.385044, lon: 78.486001, accuracy: 12 });
  });

  it("refuses when the user says no to location", async () => {
    mockLocation.permission = { granted: false, canAskAgain: true };
    expect(await readLocation()).toEqual({ ok: false, reason: "location_denied" });
  });

  it("says so when location is blocked for good, so the app can point to Settings", async () => {
    mockLocation.permission = { granted: false, canAskAgain: false };
    expect(await readLocation()).toEqual({ ok: false, reason: "location_blocked" });
  });

  it("refuses a position Android marks as coming from a fake-GPS app", async () => {
    mockLocation.position = position(17.385044, 78.486001, 5, true);
    expect(await readLocation()).toEqual({ ok: false, reason: "location_mocked" });
  });

  it("refuses a position that is too rough to trust", async () => {
    mockLocation.position = position(17.385044, 78.486001, 250);
    expect(await readLocation()).toEqual({ ok: false, reason: "location_inaccurate" });
  });

  it("treats an unknown accuracy as too rough", async () => {
    mockLocation.position = position(17.385044, 78.486001, null);
    expect(await readLocation()).toEqual({ ok: false, reason: "location_inaccurate" });
  });

  it("reports when the phone can't get a position at all", async () => {
    mockLocation.positionError = new Error("Location services are disabled");
    expect(await readLocation()).toEqual({ ok: false, reason: "location_unavailable" });
  });
});
