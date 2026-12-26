// Package geofence is the zero-knowledge location circuit.
//
// It proves one statement:
//
//	"I know a latitude and longitude that lie inside this box,
//	 and I made this proof for this exact challenge (nonce)."
//
// The latitude and longitude are PRIVATE: they never leave the device that
// makes the proof. The box and the nonce are PUBLIC: the server already knows
// them.
//
// The server (which checks proofs) and the WebAssembly prover (which makes
// them on the phone) both use this one package, so they can never disagree
// about the circuit.
package geofence

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"

	"github.com/consensys/gnark-crypto/ecc"
	"github.com/consensys/gnark/backend/groth16"
	"github.com/consensys/gnark/constraint"
	"github.com/consensys/gnark/frontend"
	"github.com/consensys/gnark/frontend/cs/r1cs"
)

// Curve is the elliptic curve every proof uses.
const Curve = ecc.BN254

// Circuits only understand whole, non-negative numbers. So a coordinate in
// degrees becomes "microdegrees, shifted to be positive":
//
//	latitude  17.385044  ->  (17.385044 + 90)  * 1,000,000 = 107385044
//	longitude 78.486671  ->  (78.486671 + 180) * 1,000,000 = 258486671
const (
	latShift = 90 * 1_000_000
	lonShift = 180 * 1_000_000
)

// Area is a rectangle on the map, in signed microdegrees
// (degrees multiplied by 1,000,000). Example: 17.3843 degrees is 17384300.
type Area struct {
	MinLat int64 `json:"minLat"`
	MaxLat int64 `json:"maxLat"`
	MinLon int64 `json:"minLon"`
	MaxLon int64 `json:"maxLon"`
}

// Validate checks the rectangle is a real place on Earth and not inside out.
func (a Area) Validate() error {
	switch {
	case a.MinLat < -latShift || a.MaxLat > latShift:
		return errors.New("latitude must be between -90 and 90 degrees")
	case a.MinLon < -lonShift || a.MaxLon > lonShift:
		return errors.New("longitude must be between -180 and 180 degrees")
	case a.MinLat >= a.MaxLat || a.MinLon >= a.MaxLon:
		return errors.New("area is empty: min must be smaller than max")
	}
	return nil
}

// Circuit is the statement being proven. gnark reads the struct tags: fields
// tagged "public" are known to the verifier, the rest stay secret.
type Circuit struct {
	// Private: only the prover knows these.
	Lat frontend.Variable
	Lon frontend.Variable

	// Public: the server supplies these when it verifies.
	MinLat frontend.Variable `gnark:",public"`
	MaxLat frontend.Variable `gnark:",public"`
	MinLon frontend.Variable `gnark:",public"`
	MaxLon frontend.Variable `gnark:",public"`
	Nonce  frontend.Variable `gnark:",public"`
}

// Define lists the rules a valid proof must satisfy.
func (c *Circuit) Define(api frontend.API) error {
	// The point is inside the box.
	api.AssertIsLessOrEqual(c.MinLat, c.Lat)
	api.AssertIsLessOrEqual(c.Lat, c.MaxLat)
	api.AssertIsLessOrEqual(c.MinLon, c.Lon)
	api.AssertIsLessOrEqual(c.Lon, c.MaxLon)

	// Tie the proof to this one challenge. A public input that appears in no
	// rule is not actually bound to the proof, so the nonce must take part in
	// a real constraint. Multiplying it by a private value does that.
	api.AssertIsEqual(api.Mul(c.Nonce, c.Lat), api.Mul(c.Lat, c.Nonce))
	return nil
}

// Compile turns the circuit into the constraint system a prover needs.
// Checking a proof needs only the verifying key, never this.
func Compile() (constraint.ConstraintSystem, error) {
	return frontend.Compile(Curve.ScalarField(), r1cs.NewBuilder, &Circuit{})
}

// publicInputs is the part of the circuit both sides fill in.
func publicInputs(area Area, nonce *big.Int) Circuit {
	return Circuit{
		MinLat: area.MinLat + latShift,
		MaxLat: area.MaxLat + latShift,
		MinLon: area.MinLon + lonShift,
		MaxLon: area.MaxLon + lonShift,
		Nonce:  nonce,
	}
}

// NewNonce returns a fresh random challenge that fits in the curve's field.
func NewNonce() *big.Int {
	buf := make([]byte, 31) // 248 bits: always below the 254-bit field size
	if _, err := rand.Read(buf); err != nil {
		panic("no secure random numbers: " + err.Error())
	}
	return new(big.Int).SetBytes(buf)
}

// Microdegrees converts degrees to signed microdegrees.
func Microdegrees(degrees float64) int64 {
	return int64(math.Round(degrees * 1_000_000))
}

// Prove makes a proof that the point (in degrees) is inside the area, bound to
// the nonce. It fails if the point is outside: no valid proof exists then.
func Prove(ccs constraint.ConstraintSystem, pk groth16.ProvingKey, latDegrees, lonDegrees float64, area Area, nonce *big.Int) ([]byte, error) {
	assignment := publicInputs(area, nonce)
	assignment.Lat = Microdegrees(latDegrees) + latShift
	assignment.Lon = Microdegrees(lonDegrees) + lonShift

	witness, err := frontend.NewWitness(&assignment, Curve.ScalarField())
	if err != nil {
		return nil, err
	}
	proof, err := groth16.Prove(ccs, pk, witness)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if _, err := proof.WriteTo(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Verify runs the real Groth16 check: is this proof valid for this area and
// this nonce? The caller must pass its OWN area and nonce, never ones the
// prover claims.
func Verify(vk groth16.VerifyingKey, proofBytes []byte, area Area, nonce *big.Int) error {
	proof := groth16.NewProof(Curve)
	if _, err := proof.ReadFrom(bytes.NewReader(proofBytes)); err != nil {
		return errors.New("proof is not in the expected format")
	}
	inputs := publicInputs(area, nonce)
	publicWitness, err := frontend.NewWitness(&inputs, Curve.ScalarField(), frontend.PublicOnly())
	if err != nil {
		return fmt.Errorf("build public witness: %w", err)
	}
	if err := groth16.Verify(proof, vk, publicWitness); err != nil {
		return errors.New("proof is not valid for this area and challenge")
	}
	return nil
}
