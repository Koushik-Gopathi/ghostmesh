import type { ProverInput, ProverResult } from "./challenge";

// The bridge to the hidden web view that runs the WebAssembly prover
// (components/prover-host.tsx). The prover only starts the first time a proof
// is needed: loading 15 MB of WebAssembly at every app launch would be waste.

type Host = {
  /** Send a message to the prover page. */
  post: (message: string) => void;
  /** Ask the page to load the prover. */
  start: () => void;
};

type Pending = { resolve: (result: ProverResult) => void; reject: (error: Error) => void; timer: ReturnType<typeof setTimeout> };

const START_TIMEOUT_MS = 45_000; // first start reads ~16 MB and compiles the circuit
const PROVE_TIMEOUT_MS = 45_000;

let host: Host | null = null;
let started = false;
let ready = false;
let readyWaiters: { resolve: () => void; reject: (error: Error) => void }[] = [];
const pending = new Map<number, Pending>();
let nextId = 1;

function settleWaiters(error: Error | null) {
  const waiters = readyWaiters;
  readyWaiters = [];
  for (const waiter of waiters) (error ? waiter.reject(error) : waiter.resolve());
}

/** Called by the prover host when its web view is ready to take messages. */
export function attachProverHost(next: Host) {
  host = next;
}

/** Called by the prover host when it unmounts. */
export function detachProverHost() {
  host = null;
  started = false;
  ready = false;
  settleWaiters(new Error("prover closed"));
  for (const [id, entry] of pending) {
    clearTimeout(entry.timer);
    entry.reject(new Error("prover closed"));
    pending.delete(id);
  }
}

/** Called by the prover host with every message the page sends. */
export function onProverMessage(raw: string) {
  let message: { type?: string; id?: number; error?: string; result?: ProverResult };
  try {
    message = JSON.parse(raw);
  } catch {
    return;
  }
  if (message.type === "ready") {
    ready = true;
    settleWaiters(null);
  } else if (message.type === "failed") {
    started = false;
    settleWaiters(new Error(message.error ?? "prover failed to start"));
  } else if (message.type === "result" && typeof message.id === "number") {
    const entry = pending.get(message.id);
    if (!entry) return;
    clearTimeout(entry.timer);
    pending.delete(message.id);
    entry.resolve(message.result ?? { error: "no result" });
  }
}

function whenReady(): Promise<void> {
  if (ready) return Promise.resolve();
  if (!host) return Promise.reject(new Error("prover host is not mounted"));
  return new Promise((resolve, reject) => {
    const waiter = {
      resolve: () => {
        clearTimeout(timer);
        resolve();
      },
      reject: (error: Error) => {
        clearTimeout(timer);
        reject(error);
      },
    };
    // A start that never answers is given up on, so the next proof starts again.
    const timer = setTimeout(() => {
      readyWaiters = readyWaiters.filter((w) => w !== waiter);
      if (!ready) started = false;
      reject(new Error("prover took too long to start"));
    }, START_TIMEOUT_MS);
    readyWaiters.push(waiter);
    if (!started) {
      started = true;
      host!.start();
    }
  });
}

/** Make a location proof in the hidden web view. Throws if the prover can't run. */
export async function proveInWebView(input: ProverInput): Promise<ProverResult> {
  await whenReady();
  const target = host;
  if (!target) throw new Error("prover host is not mounted");
  const id = nextId++;
  return new Promise<ProverResult>((resolve, reject) => {
    const timer = setTimeout(() => {
      pending.delete(id);
      reject(new Error("prover took too long"));
    }, PROVE_TIMEOUT_MS);
    pending.set(id, { resolve, reject, timer });
    target.post(JSON.stringify({ type: "prove", id, input }));
  });
}
