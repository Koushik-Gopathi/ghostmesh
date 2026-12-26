import { formatSecondsLeft, transferRate } from "./format";

describe("transferRate", () => {
  it("works out speed and time left from bytes sent so far", () => {
    // 10 MB of 50 MB in 4 seconds: 2.5 MB/s, 40 MB to go, so 16 seconds left.
    const MB = 1024 * 1024;
    expect(transferRate(10 * MB, 50 * MB, 4000)).toEqual({ bytesPerSecond: 2.5 * MB, secondsLeft: 16 });
  });

  it("has no estimate before any time has passed or any byte has gone", () => {
    expect(transferRate(0, 1000, 0)).toEqual({ bytesPerSecond: 0, secondsLeft: null });
    expect(transferRate(0, 1000, 5000)).toEqual({ bytesPerSecond: 0, secondsLeft: null });
  });

  it("has nothing left once everything is sent", () => {
    expect(transferRate(1000, 1000, 2000).secondsLeft).toBe(0);
  });
});

describe("formatSecondsLeft", () => {
  it.each([
    [null, ""],
    [0, "almost done"],
    [0.4, "almost done"],
    [16, "16 s left"],
    [59.4, "59 s left"],
    [90, "2 min left"],
    [3600, "60 min left"],
  ])("shows %p as %j", (seconds, text) => {
    expect(formatSecondsLeft(seconds)).toBe(text);
  });
});
