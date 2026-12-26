import { answerChallenge, type ChallengeDeps } from "./challenge";
import type { LocationReading } from "./location";

const challenge = {
  nonce: "123456789",
  area: { minLat: 17_384_300, maxLat: 17_385_700, minLon: 78_485_200, maxLon: 78_486_800 },
  expiresIn: 60,
};

function deps(reading: LocationReading, proverResult: { proof?: string; error?: string; code?: string }) {
  const calls: unknown[] = [];
  const d: ChallengeDeps = {
    readLocation: async () => reading,
    prove: async (input) => {
      calls.push(input);
      return proverResult;
    },
  };
  return { d, calls };
}

const here: LocationReading = { ok: true, lat: 17.385044, lon: 78.486001, accuracy: 12 };

describe("answerChallenge", () => {
  it("proves the phone's position against the server's area and nonce", async () => {
    const { d, calls } = deps(here, { proof: "cHJvb2Y=" });

    expect(await answerChallenge(challenge, d)).toEqual({ ok: true, proof: "cHJvb2Y=" });
    expect(calls).toEqual([{ lat: 17.385044, lon: 78.486001, area: challenge.area, nonce: "123456789" }]);
  });

  it("stops before proving when the location can't be used", async () => {
    const { d, calls } = deps({ ok: false, reason: "location_mocked" }, { proof: "x" });

    expect(await answerChallenge(challenge, d)).toEqual({ ok: false, error: "location_mocked" });
    expect(calls).toHaveLength(0);
  });

  it("reports 'outside the area' when the prover says the point is outside", async () => {
    const { d } = deps(here, { error: "could not prove this location is inside the area", code: "outside_area" });

    expect(await answerChallenge(challenge, d)).toEqual({ ok: false, error: "not_in_area" });
  });

  it("reports any other prover error as the prover's problem, not 'outside'", async () => {
    const { d } = deps(here, { error: "call ghostmeshLoadKey first" });

    expect(await answerChallenge(challenge, d)).toEqual({ ok: false, error: "prover_failed" });
  });

  it("reports a location reader that throws as 'can't get your location'", async () => {
    const d: ChallengeDeps = {
      readLocation: async () => {
        throw new Error("permission request failed");
      },
      prove: async () => ({ proof: "x" }),
    };

    expect(await answerChallenge(challenge, d)).toEqual({ ok: false, error: "location_unavailable" });
  });

  it("reports a broken challenge instead of guessing", async () => {
    const { d, calls } = deps(here, { proof: "x" });

    expect(await answerChallenge({ nonce: "", area: challenge.area }, d)).toEqual({ ok: false, error: "no_connection" });
    expect(await answerChallenge({ nonce: "1" }, d)).toEqual({ ok: false, error: "no_connection" });
    expect(calls).toHaveLength(0);
  });

  it("reports a prover that fails to start as its own problem", async () => {
    const d: ChallengeDeps = {
      readLocation: async () => here,
      prove: async () => {
        throw new Error("prover did not start");
      },
    };

    expect(await answerChallenge(challenge, d)).toEqual({ ok: false, error: "prover_failed" });
  });
});
