//go:build js && wasm

// The location prover, compiled to WebAssembly so the phone can run it.
//
// Build:  GOOS=js GOARCH=wasm go build -o prover.wasm ./cmd/prover-wasm
//
// It adds two functions to the JavaScript page that loads it:
//
//	ghostmeshLoadKey(bytes: Uint8Array): string
//	    Loads the proving key (zk/geofence.pk). Returns "" on success, or an
//	    error message. Call once.
//
//	ghostmeshProve(input: string): string
//	    input is JSON: {"lat":17.38,"lon":78.48,"area":{"minLat":..,"maxLat":..,
//	    "minLon":..,"maxLon":..},"nonce":"<the server's challenge>"}.
//	    Returns JSON: {"proof":"<base64>"} or {"error":"<why>"}. When the point
//	    is outside the area the error also has "code":"outside_area".
//
// The latitude and longitude go in, but only the proof comes out: it reveals
// nothing about where the device is.
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"syscall/js"

	"github.com/consensys/gnark/backend/groth16"
	"github.com/consensys/gnark/constraint"
	"github.com/consensys/gnark/logger"

	"ghostmesh/server/geofence"
)

var errOutside = errors.New("could not prove this location is inside the area")

var (
	provingKey groth16.ProvingKey
	circuit    constraint.ConstraintSystem
)

type proveInput struct {
	Lat   *float64       `json:"lat"`
	Lon   *float64       `json:"lon"`
	Area  *geofence.Area `json:"area"`
	Nonce string         `json:"nonce"`
}

func loadKey(_ js.Value, args []js.Value) any {
	if len(args) != 1 {
		return "expected the proving key bytes"
	}
	raw := make([]byte, args[0].Get("length").Int())
	js.CopyBytesToGo(raw, args[0])

	pk := groth16.NewProvingKey(geofence.Curve)
	if _, err := pk.ReadFrom(bytes.NewReader(raw)); err != nil {
		return "not a valid proving key: " + err.Error()
	}
	ccs, err := geofence.Compile()
	if err != nil {
		return "compile circuit: " + err.Error()
	}
	provingKey, circuit = pk, ccs
	return ""
}

func prove(input string) (string, error) {
	if provingKey == nil {
		return "", errors.New("call ghostmeshLoadKey first")
	}
	var in proveInput
	if err := json.Unmarshal([]byte(input), &in); err != nil {
		return "", errors.New("input is not valid JSON")
	}
	if in.Lat == nil || in.Lon == nil || in.Area == nil {
		return "", errors.New("input needs lat, lon and area")
	}
	if err := in.Area.Validate(); err != nil {
		return "", err
	}
	nonce, ok := new(big.Int).SetString(in.Nonce, 10)
	if !ok {
		return "", errors.New("nonce must be the number from the server's challenge")
	}
	proof, err := geofence.Prove(circuit, provingKey, *in.Lat, *in.Lon, *in.Area, nonce)
	if err != nil {
		// No valid proof exists for a point outside the area.
		return "", errOutside
	}
	return base64.StdEncoding.EncodeToString(proof), nil
}

func proveJS(_ js.Value, args []js.Value) any {
	result := map[string]string{}
	if len(args) != 1 {
		result["error"] = "expected one JSON string"
	} else if proof, err := prove(args[0].String()); err != nil {
		result["error"] = err.Error()
		if errors.Is(err, errOutside) {
			result["code"] = "outside_area"
		}
	} else {
		result["proof"] = proof
	}
	out, _ := json.Marshal(result)
	return string(out)
}

func main() {
	logger.Disable()
	js.Global().Set("ghostmeshLoadKey", js.FuncOf(loadKey))
	js.Global().Set("ghostmeshProve", js.FuncOf(proveJS))
	select {} // keep the functions alive
}
