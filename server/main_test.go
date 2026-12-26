package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/consensys/gnark/backend/groth16"
	"github.com/consensys/gnark/constraint"
	"github.com/consensys/gnark/logger"
	"github.com/gorilla/websocket"

	"ghostmesh/server/geofence"
)

// ---- shared test setup ----------------------------------------------------

var (
	testCCS    constraint.ConstraintSystem
	testPK     groth16.ProvingKey
	testVKPath string
)

var campus = Area{MinLat: 17_384_300, MaxLat: 17_385_700, MinLon: 78_485_200, MaxLon: 78_486_800}

const (
	insideLat, insideLon   = 17.385044, 78.486001
	outsideLat, outsideLon = 12.971600, 77.594600 // another city
)

// TestMain makes one set of keys for every test, the same way zksetup does.
func TestMain(m *testing.M) {
	logger.Disable()

	ccs, err := geofence.Compile()
	if err != nil {
		panic(err)
	}
	pk, vk, err := groth16.Setup(ccs)
	if err != nil {
		panic(err)
	}
	dir, err := os.MkdirTemp("", "ghostmesh-test")
	if err != nil {
		panic(err)
	}
	testVKPath = filepath.Join(dir, "geofence.vk")
	file, err := os.Create(testVKPath)
	if err != nil {
		panic(err)
	}
	if _, err := vk.WriteTo(file); err != nil {
		panic(err)
	}
	file.Close()
	testCCS, testPK = ccs, pk

	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func testConfig() Config {
	return Config{
		Port:           "0",
		ZKMode:         zkModeDev,
		ZKVerifyingKey: testVKPath,
		Limits: Limits{
			MaxRooms:          1000,
			MaxConnsPerIP:     200,
			ConnsPerMinute:    6000,
			CreatesPerMinute:  6000,
			JoinsPerMinute:    6000,
			MessagesPerSecond: 500,
		},
	}
}

func startApp(t *testing.T, cfg Config) (*App, string) {
	t.Helper()
	app, err := NewApp(cfg)
	if err != nil {
		t.Fatalf("start app: %v", err)
	}
	server := httptest.NewServer(app.Handler())
	t.Cleanup(func() {
		app.Close()
		server.Close()
	})
	return app, "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
}

// peer is one test device.
type peer struct {
	t      *testing.T
	conn   *websocket.Conn
	frames chan []byte // every frame the server sent, in order
}

// newPeer reads in the background. (A read that times out breaks a gorilla
// connection for good, so "did nothing arrive?" must not be asked with a
// read deadline.)
func newPeer(t *testing.T, conn *websocket.Conn) *peer {
	p := &peer{t: t, conn: conn, frames: make(chan []byte, 1024)}
	go func() {
		defer close(p.frames)
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			p.frames <- raw
		}
	}()
	t.Cleanup(func() { conn.Close() })
	return p
}

func dial(t *testing.T, url string) *peer {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	return newPeer(t, conn)
}

func (p *peer) send(msgType, roomID string, payload any) {
	p.t.Helper()
	env := map[string]any{"type": msgType, "roomId": roomID, "senderId": "test"}
	if payload != nil {
		env["payload"] = payload
	}
	if err := p.conn.WriteJSON(env); err != nil {
		p.t.Fatalf("send %s: %v", msgType, err)
	}
}

// next returns the next message, or ok=false when none arrives in time.
func (p *peer) next(wait time.Duration) (env Envelope, ok bool) {
	p.t.Helper()
	select {
	case raw, open := <-p.frames:
		if !open {
			return Envelope{}, false // the server closed the connection
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			p.t.Fatalf("server sent a frame that is not one JSON object: %q", raw)
		}
		return env, true
	case <-time.After(wait):
		return Envelope{}, false
	}
}

// closed reports whether the server ended the connection within the wait.
func (p *peer) closed(wait time.Duration) bool {
	deadline := time.After(wait)
	for {
		select {
		case _, open := <-p.frames:
			if !open {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

func (p *peer) expect(msgType string) Envelope {
	p.t.Helper()
	env, ok := p.next(3 * time.Second)
	if !ok {
		p.t.Fatalf("expected %q, got nothing", msgType)
	}
	if env.Type != msgType {
		p.t.Fatalf("expected %q, got %q with payload %s", msgType, env.Type, env.Payload)
	}
	return env
}

func (p *peer) expectError(contains string) {
	p.t.Helper()
	env := p.expect("error")
	if !strings.Contains(string(env.Payload), contains) {
		p.t.Fatalf("expected an error containing %q, got %s", contains, env.Payload)
	}
}

func (p *peer) expectNothing() {
	p.t.Helper()
	if env, ok := p.next(250 * time.Millisecond); ok {
		p.t.Fatalf("expected silence, got %q with payload %s", env.Type, env.Payload)
	}
}

var legacyInside = map[string]any{"proof": map[string]any{}, "publicSignals": []string{"1"}}
var legacyOutside = map[string]any{"proof": map[string]any{}, "publicSignals": []string{"0"}}

// openRoom makes a room with a laptop and a phone in it, dev-mode style.
func openRoom(t *testing.T, url, roomID string) (host, phone *peer) {
	t.Helper()
	host = dial(t, url)
	host.send("create_room", roomID, nil)
	host.expect("room_created")
	phone = dial(t, url)
	phone.send("join_room", roomID, legacyInside)
	phone.expect("room_joined")
	host.expect("peer_joined")
	return host, phone
}

func proveFor(t *testing.T, lat, lon float64, area Area, nonceText string) string {
	t.Helper()
	nonce, ok := new(big.Int).SetString(nonceText, 10)
	if !ok {
		t.Fatalf("bad nonce %q", nonceText)
	}
	proof, err := geofence.Prove(testCCS, testPK, lat, lon, area, nonce)
	if err != nil {
		t.Fatalf("prove: %v", err)
	}
	return base64.StdEncoding.EncodeToString(proof)
}

type challengePayload struct {
	Nonce     string `json:"nonce"`
	Area      Area   `json:"area"`
	ExpiresIn int    `json:"expiresIn"`
}

func readChallenge(t *testing.T, p *peer) challengePayload {
	t.Helper()
	var c challengePayload
	if err := json.Unmarshal(p.expect("challenge").Payload, &c); err != nil {
		t.Fatalf("challenge payload: %v", err)
	}
	return c
}

// ---- the prover ----------------------------------------------------------------
//
// The server only ever CHECKS proofs. Making one is the phone's job, so the
// prover lives here with the tests. It is the reference for what the phone's
// prover must do.

// VerifyLocation checks raw proof bytes the way the server does.
func VerifyLocation(vk groth16.VerifyingKey, proof []byte, area Area, nonce *big.Int) error {
	return (&Verifier{vk: vk}).Verify(base64.StdEncoding.EncodeToString(proof), area, nonce)
}

// ---- signaling ------------------------------------------------------------

func TestOfferAnswerReachTheOtherDevice(t *testing.T) {
	_, url := startApp(t, testConfig())
	host, phone := openRoom(t, url, "room1")

	host.send("offer", "room1", map[string]string{"sdp": "OFFER"})
	if got := phone.expect("offer"); !strings.Contains(string(got.Payload), "OFFER") {
		t.Fatalf("offer payload lost: %s", got.Payload)
	}
	host.expectNothing() // it must not echo back to the sender

	phone.send("answer", "room1", map[string]string{"sdp": "ANSWER"})
	host.expect("answer")
	phone.expectNothing()
}

func TestBurstArrivesWholeAndInOrder(t *testing.T) {
	_, url := startApp(t, testConfig())
	host, phone := openRoom(t, url, "room1")

	const count = 100
	for i := 0; i < count; i++ {
		phone.send("ice_candidate", "room1", map[string]int{"n": i})
	}
	for i := 0; i < count; i++ {
		var payload struct{ N int }
		json.Unmarshal(host.expect("ice_candidate").Payload, &payload)
		if payload.N != i {
			t.Fatalf("message %d arrived in position %d", payload.N, i)
		}
	}
}

func TestStrangerCannotSendIntoARoom(t *testing.T) {
	_, url := startApp(t, testConfig())
	host, phone := openRoom(t, url, "room1")

	stranger := dial(t, url)
	stranger.send("offer", "room1", map[string]string{"sdp": "FAKE"})
	host.expectNothing()
	phone.expectNothing()

	// Lying about the room in the message changes nothing either.
	phone.send("offer", "another-room", map[string]string{"sdp": "REAL"})
	host.expect("offer")
}

func TestRoomRules(t *testing.T) {
	_, url := startApp(t, testConfig())
	host, _ := openRoom(t, url, "room1")

	third := dial(t, url)
	third.send("join_room", "room1", legacyInside)
	third.expectError("full")

	lost := dial(t, url)
	lost.send("join_room", "nope1", legacyInside)
	lost.expectError("does not exist")

	outside := dial(t, url)
	outside.send("join_room", "room1", legacyOutside)
	outside.expectError("geofence")

	for _, badID := range []string{"", "ab", "../etc", "has space", strings.Repeat("x", 65)} {
		c := dial(t, url)
		c.send("create_room", badID, nil)
		c.expectError("invalid room id")
	}

	dup := dial(t, url)
	dup.send("create_room", "room1", nil)
	dup.expectError("already exists")

	host.send("create_room", "room2", nil)
	host.expectError("already in a room")
}

func TestLeavingARoom(t *testing.T) {
	app, url := startApp(t, testConfig())
	host, phone := openRoom(t, url, "room1")

	// The phone leaves: the room stays open for another phone.
	phone.conn.Close()
	left := host.expect("peer_left")
	if !strings.Contains(string(left.Payload), `"roomClosed":false`) {
		t.Fatalf("room should stay open: %s", left.Payload)
	}
	phone2 := dial(t, url)
	phone2.send("join_room", "room1", legacyInside)
	phone2.expect("room_joined")
	host.expect("peer_joined")

	// The laptop leaves: the room is gone.
	host.conn.Close()
	left = phone2.expect("peer_left")
	if !strings.Contains(string(left.Payload), `"roomClosed":true`) {
		t.Fatalf("room should be closed: %s", left.Payload)
	}
	if rooms, _ := app.hub.Counts(); rooms != 0 {
		t.Fatalf("%d rooms left in memory", rooms)
	}
}

func TestRoomExpiresWhenNobodyJoins(t *testing.T) {
	app, url := startApp(t, testConfig())
	host := dial(t, url)
	host.send("create_room", "room1", nil)
	host.expect("room_created")

	app.hub.removeExpiredRooms(time.Now().Add(roomTTL - time.Second))
	host.expectNothing() // not yet

	app.hub.removeExpiredRooms(time.Now().Add(roomTTL + time.Second))
	host.expect("room_expired")
	if rooms, _ := app.hub.Counts(); rooms != 0 {
		t.Fatal("expired room still in memory")
	}

	// A room in use is never expired.
	host2, _ := openRoom(t, url, "room2")
	app.hub.removeExpiredRooms(time.Now().Add(roomTTL * 10))
	host2.expectNothing()
}

// ---- location proof -------------------------------------------------------

func TestRealProofLetsThePhoneIn(t *testing.T) {
	_, url := startApp(t, testConfig())
	host := dial(t, url)
	host.send("create_room", "room1", map[string]any{"area": campus})
	host.expect("room_created")

	phone := dial(t, url)
	phone.send("join_room", "room1", nil)
	c := readChallenge(t, phone)
	if c.Area != campus {
		t.Fatalf("challenge carries the wrong area: %+v", c.Area)
	}

	phone.send("proof", "room1", map[string]string{"proof": proveFor(t, insideLat, insideLon, c.Area, c.Nonce)})
	phone.expect("room_joined")
	host.expect("peer_joined")
}

func TestBadProofsAreRefused(t *testing.T) {
	_, url := startApp(t, testConfig())
	host := dial(t, url)
	host.send("create_room", "room1", map[string]any{"area": campus})
	host.expect("room_created")

	attempt := func(name string, makeProof func(c challengePayload) string) {
		phone := dial(t, url)
		phone.send("join_room", "room1", nil)
		c := readChallenge(t, phone)
		phone.send("proof", "room1", map[string]string{"proof": makeProof(c)})
		env, ok := phone.next(3 * time.Second)
		if !ok || env.Type != "error" || !strings.Contains(string(env.Payload), "verification failed") {
			t.Fatalf("%s: expected a verification error, got %q %s", name, env.Type, env.Payload)
		}
	}

	attempt("all-zero proof", func(challengePayload) string {
		return base64.StdEncoding.EncodeToString(make([]byte, 256))
	})
	attempt("random text", func(challengePayload) string { return "bm90IGEgcHJvb2Y=" })
	attempt("empty", func(challengePayload) string { return "" })
	attempt("not base64", func(challengePayload) string { return "!!!not-base64!!!" })

	// Proving you are somewhere else, then presenting it for this room.
	elsewhere := Area{MinLat: 12_971_000, MaxLat: 12_972_000, MinLon: 77_594_000, MaxLon: 77_595_000}
	attempt("proof for a different area", func(c challengePayload) string {
		return proveFor(t, 12.9716, 77.5946, elsewhere, c.Nonce)
	})

	// A valid proof made for an earlier challenge.
	attempt("replayed proof", func(c challengePayload) string {
		return proveFor(t, insideLat, insideLon, campus, "424242")
	})

	host.expectNothing() // nobody got in
}

func TestChallengeWorksOnlyOnce(t *testing.T) {
	_, url := startApp(t, testConfig())
	host := dial(t, url)
	host.send("create_room", "room1", map[string]any{"area": campus})
	host.expect("room_created")

	phone := dial(t, url)
	phone.send("join_room", "room1", nil)
	c := readChallenge(t, phone)
	good := proveFor(t, insideLat, insideLon, c.Area, c.Nonce)

	// A wrong answer burns the challenge...
	phone.send("proof", "room1", map[string]string{"proof": "bm90IGEgcHJvb2Y="})
	phone.expectError("verification failed")
	// ...so even the correct proof for it is refused afterwards.
	phone.send("proof", "room1", map[string]string{"proof": good})
	phone.expectError("no challenge is waiting")
	host.expectNothing()

	// A proof without ever asking is refused too.
	fresh := dial(t, url)
	fresh.send("proof", "room1", map[string]string{"proof": good})
	fresh.expectError("no challenge is waiting")
}

func TestEnforceModeRefusesThePlaceholder(t *testing.T) {
	cfg := testConfig()
	cfg.ZKMode = zkModeEnforce
	_, url := startApp(t, cfg)

	noArea := dial(t, url)
	noArea.send("create_room", "room0", nil)
	noArea.expectError("requires an area")

	host := dial(t, url)
	host.send("create_room", "room1", map[string]any{"area": campus})
	host.expect("room_created")

	cheat := dial(t, url)
	cheat.send("join_room", "room1", legacyInside)
	cheat.expectError("requires a real location proof")
	host.expectNothing()

	phone := dial(t, url)
	phone.send("join_room", "room1", nil)
	c := readChallenge(t, phone)
	phone.send("proof", "room1", map[string]string{"proof": proveFor(t, insideLat, insideLon, c.Area, c.Nonce)})
	phone.expect("room_joined")
	host.expect("peer_joined")
}

func TestEnforceModeNeedsTheKey(t *testing.T) {
	cfg := testConfig()
	cfg.ZKMode = zkModeEnforce
	cfg.ZKVerifyingKey = filepath.Join(t.TempDir(), "missing.vk")
	if _, err := NewApp(cfg); err == nil {
		t.Fatal("enforce mode started without a verifying key")
	}
}

func TestInvalidAreaIsRefused(t *testing.T) {
	_, url := startApp(t, testConfig())
	c := dial(t, url)
	c.send("create_room", "room1", map[string]any{"area": Area{MinLat: 10, MaxLat: 5, MinLon: 0, MaxLon: 9}})
	c.expectError("invalid area")
}

// ---- rate limiting --------------------------------------------------------

func TestMessageFloodIsDropped(t *testing.T) {
	cfg := testConfig()
	cfg.Limits.MessagesPerSecond = 5 // burst of 10
	_, url := startApp(t, cfg)
	host, phone := openRoom(t, url, "room1")

	for i := 0; i < 60; i++ {
		phone.send("ice_candidate", "room1", map[string]int{"n": i})
	}
	delivered := 0
	for {
		if _, ok := host.next(300 * time.Millisecond); !ok {
			break
		}
		delivered++
	}
	if delivered >= 60 || delivered == 0 {
		t.Fatalf("flood of 60: %d delivered, expected only the allowed burst", delivered)
	}
	phone.expectError("too many messages")
}

func TestFloodingConnectionIsClosed(t *testing.T) {
	cfg := testConfig()
	cfg.Limits.MessagesPerSecond = 1
	_, url := startApp(t, cfg)
	c := dial(t, url)

	for i := 0; i < maxRateViolations+50; i++ {
		if err := c.conn.WriteJSON(map[string]string{"type": "ice_candidate"}); err != nil {
			return // already closed by the server
		}
	}
	if !c.closed(3 * time.Second) {
		t.Fatal("flooding connection was not closed")
	}
}

func TestJoinAttemptsAreLimited(t *testing.T) {
	cfg := testConfig()
	cfg.Limits.JoinsPerMinute = 8 // burst of 3
	_, url := startApp(t, cfg)
	guesser := dial(t, url)

	limited := false
	for i := 0; i < 10; i++ {
		guesser.send("join_room", fmt.Sprintf("guess%d", i), legacyInside)
		env := guesser.expect("error")
		if strings.Contains(string(env.Payload), "too many join attempts") {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("10 wrong guesses in a row were never slowed down")
	}
}

func TestRoomCreationIsLimited(t *testing.T) {
	cfg := testConfig()
	cfg.Limits.CreatesPerMinute = 8 // burst of 3
	_, url := startApp(t, cfg)

	limited := false
	for i := 0; i < 10 && !limited; i++ {
		c := dial(t, url)
		c.send("create_room", fmt.Sprintf("room%d", i), nil)
		env, _ := c.next(3 * time.Second)
		limited = env.Type == "error" && strings.Contains(string(env.Payload), "too many rooms")
	}
	if !limited {
		t.Fatal("room creation was never limited")
	}
}

func TestConnectionCapPerAddress(t *testing.T) {
	cfg := testConfig()
	cfg.Limits.MaxConnsPerIP = 2
	_, url := startApp(t, cfg)

	first := dial(t, url)
	dial(t, url)

	_, resp, err := websocket.DefaultDialer.Dial(url, nil)
	if err == nil {
		t.Fatal("third connection from one address was accepted")
	}
	if resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %v", resp)
	}

	// Closing one frees a slot.
	first.conn.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err == nil {
			conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("slot was not released after a connection closed")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestNewConnectionsAreLimited(t *testing.T) {
	cfg := testConfig()
	cfg.Limits.ConnsPerMinute = 12 // burst of 3
	_, url := startApp(t, cfg)

	refused := false
	for i := 0; i < 10 && !refused; i++ {
		conn, resp, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			refused = resp != nil && resp.StatusCode == http.StatusTooManyRequests
			continue
		}
		conn.Close()
	}
	if !refused {
		t.Fatal("rapid reconnecting was never refused")
	}
}

func TestMaxRooms(t *testing.T) {
	cfg := testConfig()
	cfg.Limits.MaxRooms = 2
	_, url := startApp(t, cfg)
	for i := 0; i < 2; i++ {
		c := dial(t, url)
		c.send("create_room", fmt.Sprintf("room%d", i), nil)
		c.expect("room_created")
	}
	c := dial(t, url)
	c.send("create_room", "room9", nil)
	c.expectError("capacity")
}

// ---- origin and client IP -------------------------------------------------

func TestAllowedOrigins(t *testing.T) {
	cfg := testConfig()
	cfg.AllowedOrigins = []string{"https://ghostmesh.app"}
	_, url := startApp(t, cfg)

	try := func(origin string) error {
		header := http.Header{}
		if origin != "" {
			header.Set("Origin", origin)
		}
		conn, _, err := websocket.DefaultDialer.Dial(url, header)
		if err == nil {
			conn.Close()
		}
		return err
	}
	if err := try("https://ghostmesh.app"); err != nil {
		t.Fatalf("allowed website refused: %v", err)
	}
	if err := try(""); err != nil {
		t.Fatalf("native app (no Origin header) refused: %v", err)
	}
	if err := try("https://evil.example"); err == nil {
		t.Fatal("unknown website was allowed to connect")
	}
}

func TestClientIP(t *testing.T) {
	request := httptest.NewRequest("GET", "/ws", nil)
	request.RemoteAddr = "10.0.0.7:5555"
	request.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")

	if got := clientIP(request, false); got != "10.0.0.7" {
		t.Fatalf("header trusted without TRUST_PROXY: %s", got)
	}
	if got := clientIP(request, true); got != "203.0.113.9" {
		t.Fatalf("real client not read from header: %s", got)
	}
	request.Header.Set("X-Forwarded-For", "not-an-ip")
	if got := clientIP(request, true); got != "10.0.0.7" {
		t.Fatalf("garbage header should fall back: %s", got)
	}
}

// ---- configuration --------------------------------------------------------

func TestConfig(t *testing.T) {
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8080" || cfg.ZKMode != zkModeDev || cfg.TrustProxy || len(cfg.AllowedOrigins) != 0 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	t.Setenv("PORT", "10000")
	t.Setenv("TRUST_PROXY", "true")
	t.Setenv("ZK_MODE", "ENFORCE")
	t.Setenv("ALLOWED_ORIGINS", "https://a.example, https://b.example")
	cfg, err = LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "10000" || !cfg.TrustProxy || cfg.ZKMode != zkModeEnforce || len(cfg.AllowedOrigins) != 2 {
		t.Fatalf("settings not read: %+v", cfg)
	}

	t.Setenv("ZK_MODE", "maybe")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("unknown ZK_MODE accepted")
	}
}

func TestHealthEndpoint(t *testing.T) {
	app, url := startApp(t, testConfig())
	openRoom(t, url, "room1")

	recorder := httptest.NewRecorder()
	app.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/healthz", nil))
	var health map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &health); err != nil {
		t.Fatalf("healthz is not JSON: %s", recorder.Body.String())
	}
	if health["status"] != "ok" || health["active_rooms"] != float64(1) || health["connections"] != float64(2) {
		t.Fatalf("unexpected health: %v", health)
	}
}

// ---- the circuit itself ------------------------------------------------------

func circuitSetup(t *testing.T) (groth16.ProvingKey, groth16.VerifyingKey, func(lat, lon float64, area Area, nonce *big.Int) ([]byte, error)) {
	t.Helper()
	ccs, err := geofence.Compile()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pk, vk, err := groth16.Setup(ccs)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	prove := func(lat, lon float64, area Area, nonce *big.Int) ([]byte, error) {
		return geofence.Prove(ccs, pk, lat, lon, area, nonce)
	}
	return pk, vk, prove
}

func TestProofInsideAreaVerifies(t *testing.T) {
	_, vk, prove := circuitSetup(t)
	nonce := geofence.NewNonce()

	proof, err := prove(insideLat, insideLon, campus, nonce)
	if err != nil {
		t.Fatalf("a point inside the area must be provable: %v", err)
	}
	if err := VerifyLocation(vk, proof, campus, nonce); err != nil {
		t.Fatalf("valid proof rejected: %v", err)
	}
}

func TestPointOutsideAreaCannotBeProven(t *testing.T) {
	_, _, prove := circuitSetup(t)
	nonce := geofence.NewNonce()

	if _, err := prove(outsideLat, outsideLon, campus, nonce); err == nil {
		t.Fatal("a point outside the area produced a proof")
	}
}

func TestProofIsBoundToItsNonce(t *testing.T) {
	_, vk, prove := circuitSetup(t)
	nonce := geofence.NewNonce()
	otherNonce := geofence.NewNonce()

	proof, err := prove(insideLat, insideLon, campus, nonce)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyLocation(vk, proof, campus, otherNonce); err == nil {
		t.Fatal("proof was accepted with a different nonce: replay is possible")
	}
}

func TestProofIsBoundToItsArea(t *testing.T) {
	_, vk, prove := circuitSetup(t)
	nonce := geofence.NewNonce()

	// The cheat: draw a box around where you really are, prove that,
	// then present the proof for the campus.
	home := Area{MinLat: 12_971_000, MaxLat: 12_972_000, MinLon: 77_594_000, MaxLon: 77_595_000}
	proof, err := prove(outsideLat, outsideLon, home, nonce)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyLocation(vk, proof, campus, nonce); err == nil {
		t.Fatal("proof for a different area was accepted")
	}
}

func TestGarbageProofIsRejected(t *testing.T) {
	_, vk, _ := circuitSetup(t)
	nonce := geofence.NewNonce()

	for name, proof := range map[string][]byte{
		"empty":     {},
		"all zeros": make([]byte, 256),
		"text":      []byte("this is not a proof"),
	} {
		if err := VerifyLocation(vk, proof, campus, nonce); err == nil {
			t.Fatalf("%s proof was accepted", name)
		}
	}
}

func TestTamperedProofIsRejected(t *testing.T) {
	_, vk, prove := circuitSetup(t)
	nonce := geofence.NewNonce()

	proof, err := prove(insideLat, insideLon, campus, nonce)
	if err != nil {
		t.Fatal(err)
	}
	proof[len(proof)/2] ^= 0x01 // flip one bit
	if err := VerifyLocation(vk, proof, campus, nonce); err == nil {
		t.Fatal("a proof with one flipped bit was accepted")
	}
}

func TestEdgesOfTheAreaCount(t *testing.T) {
	_, vk, prove := circuitSetup(t)
	nonce := geofence.NewNonce()

	// Exactly on the corner is still inside.
	proof, err := prove(17.384300, 78.485200, campus, nonce)
	if err != nil {
		t.Fatalf("corner point should be provable: %v", err)
	}
	if err := VerifyLocation(vk, proof, campus, nonce); err != nil {
		t.Fatal(err)
	}
	// One microdegree outside is not.
	if _, err := prove(17.384299, 78.485200, campus, nonce); err == nil {
		t.Fatal("a point one step outside the area produced a proof")
	}
}

func TestNegativeCoordinatesWork(t *testing.T) {
	_, vk, prove := circuitSetup(t)
	nonce := geofence.NewNonce()

	// Southern and western hemispheres have negative degrees.
	rio := Area{MinLat: -22_920_000, MaxLat: -22_900_000, MinLon: -43_190_000, MaxLon: -43_170_000}
	proof, err := prove(-22.910000, -43.180000, rio, nonce)
	if err != nil {
		t.Fatalf("negative coordinates should be provable: %v", err)
	}
	if err := VerifyLocation(vk, proof, rio, nonce); err != nil {
		t.Fatal(err)
	}
}

func TestAreaValidate(t *testing.T) {
	bad := []Area{
		{MinLat: 10, MaxLat: 5, MinLon: 0, MaxLon: 10},          // inside out
		{MinLat: 0, MaxLat: 0, MinLon: 0, MaxLon: 10},           // no height
		{MinLat: -91_000_000, MaxLat: 0, MinLon: 0, MaxLon: 10}, // off the map
		{MinLat: 0, MaxLat: 10, MinLon: 0, MaxLon: 181_000_000}, // off the map
	}
	for _, area := range bad {
		if area.Validate() == nil {
			t.Fatalf("invalid area accepted: %+v", area)
		}
	}
	if err := campus.Validate(); err != nil {
		t.Fatalf("valid area rejected: %v", err)
	}
}

// The key files in zk/ are what a real server and real phones use. This checks
// that the server's default path finds them, and that the two files are a
// matching pair: a proof made with the proving key passes the verifying key.
func TestShippedKeysWorkWithDefaultSettings(t *testing.T) {
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ZKVerifyingKey != "zk/geofence.vk" {
		t.Fatalf("default key path is %q, but zksetup writes zk/geofence.vk", cfg.ZKVerifyingKey)
	}
	verifier, err := LoadVerifier(cfg.ZKVerifyingKey)
	if err != nil {
		t.Fatalf("the server cannot load its own key file: %v", err)
	}

	file, err := os.Open("zk/geofence.pk")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	pk := groth16.NewProvingKey(proofCurve)
	if _, err := pk.ReadFrom(file); err != nil {
		t.Fatalf("zk/geofence.pk is not a valid proving key: %v", err)
	}

	nonce := geofence.NewNonce()
	proof, err := geofence.Prove(testCCS, pk, insideLat, insideLon, campus, nonce)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifier.Verify(base64.StdEncoding.EncodeToString(proof), campus, nonce); err != nil {
		t.Fatalf("zk/geofence.pk and zk/geofence.vk are not a matching pair: %v", err)
	}

	// With default settings the app must come up with the verifier loaded.
	app, err := NewApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if app.verifier == nil {
		t.Fatal("server started without its verifier even though the key file exists")
	}
}

// ---- error codes ---------------------------------------------------------------

// expectCode reads the next error and checks its machine-readable code. Clients
// decide what to show from the code, so rewording a message can't break them.
func (p *peer) expectCode(code string) {
	p.t.Helper()
	var payload struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	env := p.expect("error")
	if err := json.Unmarshal(env.Payload, &payload); err != nil {
		p.t.Fatalf("error payload is not JSON: %s", env.Payload)
	}
	if payload.Code != code {
		p.t.Fatalf("expected code %q, got %q (message %q)", code, payload.Code, payload.Message)
	}
	if payload.Message == "" {
		p.t.Fatalf("code %q came without a message", code)
	}
}

func TestErrorsCarryCodes(t *testing.T) {
	_, url := startApp(t, testConfig())
	host, _ := openRoom(t, url, "room1")

	c := dial(t, url)
	c.send("join_room", "nope1", legacyInside)
	c.expectCode("room_not_found")

	c = dial(t, url)
	c.send("join_room", "room1", legacyInside)
	c.expectCode("room_full")

	c = dial(t, url)
	c.send("create_room", "room1", nil)
	c.expectCode("room_exists")

	c = dial(t, url)
	c.send("create_room", "ab", nil)
	c.expectCode("invalid_room_id")

	host.send("create_room", "room2", nil)
	host.expectCode("already_in_room")

	c = dial(t, url)
	c.send("create_room", "room3", map[string]any{"area": Area{MinLat: 10, MaxLat: 5, MinLon: 0, MaxLon: 9}})
	c.expectCode("invalid_area")

	// The placeholder proof saying "outside".
	gate := dial(t, url)
	gate.send("create_room", "gated", map[string]any{"area": campus})
	gate.expect("room_created")
	c = dial(t, url)
	c.send("join_room", "gated", legacyOutside)
	c.expectCode("outside_area")

	// A real but bad proof.
	c = dial(t, url)
	c.send("join_room", "gated", nil)
	readChallenge(t, c)
	c.send("proof", "gated", map[string]string{"proof": base64.StdEncoding.EncodeToString(make([]byte, 256))})
	c.expectCode("proof_invalid")

	c = dial(t, url)
	c.send("proof", "gated", map[string]string{"proof": "x"})
	c.expectCode("no_challenge")
}

func TestEnforceModeErrorCodes(t *testing.T) {
	cfg := testConfig()
	cfg.ZKMode = zkModeEnforce
	_, url := startApp(t, cfg)

	c := dial(t, url)
	c.send("create_room", "room0", nil)
	c.expectCode("area_required")

	host := dial(t, url)
	host.send("create_room", "room1", map[string]any{"area": campus})
	host.expect("room_created")
	c = dial(t, url)
	c.send("join_room", "room1", legacyInside)
	c.expectCode("proof_required")
}

func TestRateLimitErrorCode(t *testing.T) {
	cfg := testConfig()
	cfg.Limits.JoinsPerMinute = 8 // burst of 3
	_, url := startApp(t, cfg)
	c := dial(t, url)
	for i := 0; i < 10; i++ {
		c.send("join_room", fmt.Sprintf("guess%d", i), legacyInside)
		var payload struct{ Code string }
		json.Unmarshal(c.expect("error").Payload, &payload)
		if payload.Code == "rate_limited" {
			return
		}
	}
	t.Fatal("never got a rate_limited code")
}

// ---- relay settings --------------------------------------------------------------

func TestRoomMessagesCarryRelaySettings(t *testing.T) {
	cfg := testConfig()
	cfg.IceServers = []ICEServer{{URLs: []string{"turn:relay.example.com:3478"}, Username: "user", Credential: "pass"}}
	_, url := startApp(t, cfg)

	readServers := func(env Envelope) []ICEServer {
		t.Helper()
		var payload struct {
			IceServers []ICEServer `json:"iceServers"`
		}
		if err := json.Unmarshal(env.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		return payload.IceServers
	}

	host := dial(t, url)
	host.send("create_room", "room1", nil)
	if got := readServers(host.expect("room_created")); len(got) != 1 || got[0].Credential != "pass" {
		t.Fatalf("laptop got relay settings %+v", got)
	}
	phone := dial(t, url)
	phone.send("join_room", "room1", legacyInside)
	if got := readServers(phone.expect("room_joined")); len(got) != 1 || got[0].URLs[0] != "turn:relay.example.com:3478" {
		t.Fatalf("phone got relay settings %+v", got)
	}
}

func TestNoRelaySettingsWhenNoneConfigured(t *testing.T) {
	_, url := startApp(t, testConfig())
	host := dial(t, url)
	host.send("create_room", "room1", nil)
	if payload := string(host.expect("room_created").Payload); strings.Contains(payload, "iceServers") {
		t.Fatalf("relay settings sent without any configured: %s", payload)
	}
}

func TestRelaySettingsFromEnvironment(t *testing.T) {
	t.Setenv("TURN_URLS", "turn:relay.example.com:3478, turns:relay.example.com:443?transport=tcp")
	t.Setenv("TURN_USERNAME", "user")
	t.Setenv("TURN_CREDENTIAL", "pass")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	want := []ICEServer{{
		URLs:       []string{"turn:relay.example.com:3478", "turns:relay.example.com:443?transport=tcp"},
		Username:   "user",
		Credential: "pass",
	}}
	if fmt.Sprint(cfg.IceServers) != fmt.Sprint(want) {
		t.Fatalf("got %+v", cfg.IceServers)
	}

	t.Setenv("TURN_CREDENTIAL", "")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("TURN_URLS without a credential was accepted")
	}
}

// ---- the WebAssembly prover (what the phone runs) --------------------------------

// buildWasmProver compiles cmd/prover-wasm and returns a function that runs it
// in Node.js the way the phone's web view will: load the proving key, then ask
// for a proof. Skips when Node.js is not installed.
func buildWasmProver(t *testing.T) func(input map[string]any) map[string]string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	wasm := filepath.Join(dir, "prover.wasm")
	build := exec.Command("go", "build", "-o", wasm, "./cmd/prover-wasm")
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build prover: %v\n%s", err, out)
	}
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	wasmExec := filepath.Join(strings.TrimSpace(string(goroot)), "lib", "wasm", "wasm_exec.js")
	harness := filepath.Join(dir, "harness.js")
	script := `
const fs = require("fs");
require(process.argv[2]);
(async () => {
  const go = new Go();
  const { instance } = await WebAssembly.instantiate(fs.readFileSync(process.argv[3]), go.importObject);
  go.run(instance);
  const loaded = ghostmeshLoadKey(new Uint8Array(fs.readFileSync(process.argv[4])));
  if (loaded) { console.log(JSON.stringify({ error: loaded })); process.exit(0); }
  console.log(ghostmeshProve(process.argv[5]));
  process.exit(0);
})();
`
	if err := os.WriteFile(harness, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	return func(input map[string]any) map[string]string {
		t.Helper()
		raw, _ := json.Marshal(input)
		out, err := exec.Command(node, harness, wasmExec, wasm, "zk/geofence.pk", string(raw)).Output()
		if err != nil {
			t.Fatalf("run prover: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		var result map[string]string
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &result); err != nil {
			t.Fatalf("prover printed %q", out)
		}
		return result
	}
}

func TestWasmProverMakesProofsTheServerAccepts(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a WebAssembly binary")
	}
	prove := buildWasmProver(t)
	verifier, err := LoadVerifier("zk/geofence.vk")
	if err != nil {
		t.Fatal(err)
	}
	nonce := geofence.NewNonce()

	inside := prove(map[string]any{"lat": insideLat, "lon": insideLon, "area": campus, "nonce": nonce.String()})
	if inside["error"] != "" {
		t.Fatalf("prover failed for a point inside: %s", inside["error"])
	}
	if err := verifier.Verify(inside["proof"], campus, nonce); err != nil {
		t.Fatalf("server rejected the WebAssembly proof: %v", err)
	}
	if err := verifier.Verify(inside["proof"], campus, geofence.NewNonce()); err == nil {
		t.Fatal("WebAssembly proof was accepted for a different challenge")
	}

	outside := prove(map[string]any{"lat": outsideLat, "lon": outsideLon, "area": campus, "nonce": nonce.String()})
	if outside["proof"] != "" || outside["code"] != "outside_area" {
		t.Fatalf("a point outside the area produced a proof: %v", outside)
	}
}
