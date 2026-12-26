import { parseRoomLink } from "./room-link";

describe("parseRoomLink", () => {
  it("reads the planned link format, with the secret after #", () => {
    expect(parseRoomLink("https://ghostmesh.app/r/7f3k#k=Z2hvc3RtZXNoLWRldi10ZXN0LXNlY3JldC0wMDAwMDAw")).toEqual({
      roomId: "7f3k",
      secret: "Z2hvc3RtZXNoLWRldi10ZXN0LXNlY3JldC0wMDAwMDAw",
    });
  });

  it("reads a bare room ID", () => {
    expect(parseRoomLink("room_8f3a2c")).toEqual({ roomId: "room_8f3a2c", secret: null });
  });

  it("reads JSON, with or without a secret", () => {
    expect(parseRoomLink('{"roomId":"abc123","secret":"s3cr3tKEY-123456"}')).toEqual({
      roomId: "abc123",
      secret: "s3cr3tKEY-123456",
    });
    expect(parseRoomLink('{"roomId":"abc123"}')).toEqual({ roomId: "abc123", secret: null });
  });

  it("reads dev links with the room in the query or the path", () => {
    expect(parseRoomLink("http://192.168.1.5:5173/join?room=abc123")).toEqual({ roomId: "abc123", secret: null });
    expect(parseRoomLink("http://localhost:5173/room/abc123")).toEqual({ roomId: "abc123", secret: null });
  });

  it("ignores surrounding whitespace", () => {
    expect(parseRoomLink("  room_8f3a2c\n")).toEqual({ roomId: "room_8f3a2c", secret: null });
  });

  it.each([
    ["a UPI payment QR", "upi://pay?pa=shop@okaxis&pn=Shop"],
    ["an unrelated website", "https://www.google.com/search?q=hello"],
    ["a WiFi QR", "WIFI:T:WPA;S:MyNet;P:pass1234;;"],
    ["a too-short ID", "ab"],
    ["an empty string", ""],
  ])("rejects %s", (_name, text) => {
    expect(parseRoomLink(text)).toBeNull();
  });
});
