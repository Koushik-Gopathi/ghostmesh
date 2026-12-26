import type { ErrorCode } from "./errors";
import type { LocationReading } from "./location";

// The server's "challenge": prove you are inside this area, mixing in this
// one-time number so the proof can't be reused.
export type Area = { minLat: number; maxLat: number; minLon: number; maxLon: number };
export type Challenge = { nonce?: string; area?: Area; expiresIn?: number };

export type ProverInput = { lat: number; lon: number; area: Area; nonce: string };
export type ProverResult = { proof?: string; error?: string };

export type ChallengeDeps = {
  readLocation: () => Promise<LocationReading>;
  prove: (input: ProverInput) => Promise<ProverResult>;
};

export type ChallengeAnswer = { ok: true; proof: string } | { ok: false; error: ErrorCode };

// Read the phone's position and turn it into a proof for this challenge. The
// position only goes into the prover on this phone; just the proof comes back.
export async function answerChallenge(challenge: Challenge, deps: ChallengeDeps): Promise<ChallengeAnswer> {
  const { nonce, area } = challenge;
  if (!nonce || !area) return { ok: false, error: "no_connection" };

  const reading = await deps.readLocation();
  if (!reading.ok) return { ok: false, error: reading.reason };

  let result: ProverResult;
  try {
    result = await deps.prove({ lat: reading.lat, lon: reading.lon, area, nonce });
  } catch {
    return { ok: false, error: "prover_failed" };
  }
  if (!result.proof) return { ok: false, error: "not_in_area" };
  return { ok: true, proof: result.proof };
}
