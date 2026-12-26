import { iceServersToUse, mapServerError } from "./protocol";

describe("mapServerError", () => {
  it.each([
    ["room_not_found", "qr_expired"],
    ["room_full", "room_full"],
    ["outside_area", "not_in_area"],
    ["proof_invalid", "not_in_area"],
    ["proof_required", "proof_required"],
    ["challenge_expired", "qr_expired"],
  ])("maps the server code %s to the %s screen", (code, screen) => {
    expect(mapServerError({ code, message: "anything" })).toBe(screen);
  });

  it("trusts the code over the message", () => {
    expect(mapServerError({ code: "room_full", message: "room does not exist or expired" })).toBe("room_full");
  });

  it("shows the generic connection error for an unknown code", () => {
    expect(mapServerError({ code: "something_new", message: "room is full" })).toBe("no_connection");
  });

  describe("older servers that send no code", () => {
    it.each([
      ["room does not exist or expired", "qr_expired"],
      ["room is full (max 2 peers)", "room_full"],
      ["zk-snark verification failed: coordinates fall outside designated geofence boundary", "not_in_area"],
      ["something else went wrong", "no_connection"],
    ])("reads %j as %s", (message, screen) => {
      expect(mapServerError({ message })).toBe(screen);
    });
  });

  it("handles a missing payload", () => {
    expect(mapServerError(undefined)).toBe("no_connection");
  });
});

describe("iceServersToUse", () => {
  const stun = [{ urls: "stun:stun.l.google.com:19302" }];
  const relay = { urls: ["turn:relay.example.com:3478"], username: "u", credential: "p" };

  it("uses the public STUN servers when the server sends no relay", () => {
    expect(iceServersToUse(null, stun)).toEqual(stun);
    expect(iceServersToUse([], stun)).toEqual(stun);
  });

  it("keeps the STUN servers and adds the server's relay", () => {
    expect(iceServersToUse([relay], stun)).toEqual([...stun, relay]);
  });
});
