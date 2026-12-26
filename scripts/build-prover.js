// Builds the location prover (server/cmd/prover-wasm) into the app.
//
//   npm run build:prover
//
// Writes assets/prover/: prover.wasm, wasm_exec.js (Go's loader for it) and
// geofence.pk (the proving key). The app's hidden prover page loads these.
// Run it again whenever the circuit or the proving key changes.
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");

const root = path.join(__dirname, "..");
const server = path.join(root, "server");
const out = path.join(root, "assets", "prover");
fs.mkdirSync(out, { recursive: true });

execFileSync("go", ["build", "-trimpath", "-ldflags=-s -w", "-o", path.join(out, "prover.wasm"), "./cmd/prover-wasm"], {
  cwd: server,
  stdio: "inherit",
  env: { ...process.env, GOOS: "js", GOARCH: "wasm" },
});

const goroot = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
fs.copyFileSync(path.join(goroot, "lib", "wasm", "wasm_exec.js"), path.join(out, "wasm_exec.js"));
fs.copyFileSync(path.join(server, "zk", "geofence.pk"), path.join(out, "geofence.pk"));

for (const name of fs.readdirSync(out)) {
  const size = fs.statSync(path.join(out, name)).size;
  console.log(`${name.padEnd(14)} ${(size / 1048576).toFixed(1)} MB`);
}
