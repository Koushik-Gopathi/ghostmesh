package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/consensys/gnark/backend/groth16"
	"github.com/consensys/gnark/constraint"
	"github.com/consensys/gnark/logger"
	"github.com/gorilla/websocket"
	"github.com/pion/logging"
	"github.com/pion/turn/v4"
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

	ccs, err := CompileCircuit()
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
	proof, err := ProveLocation(testCCS, testPK, lat, lon, area, nonce)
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

// ---- TLS ------------------------------------------------------------------

// writeTestCertificate makes a self-signed certificate for 127.0.0.1.
func writeTestCertificate(t *testing.T) (certPath, keyPath string, pool *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "ghostmesh-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:                  true,
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certPath, keyPath = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	pool = x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return certPath, keyPath, pool
}

func freePort(t *testing.T, network string) int {
	t.Helper()
	if network == "udp" {
		conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		return conn.LocalAddr().(*net.UDPAddr).Port
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// pipeListener hands the server one end of an in-memory connection for each
// dial. The TLS tests use it instead of a real network port because antivirus
// software that inspects HTTPS (Avast does this on the development laptop)
// replaces the certificate on real connections, even ones to 127.0.0.1.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
}

func newPipeListener() *pipeListener {
	return &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	select {
	case <-l.closed:
	default:
		close(l.closed)
	}
	return nil
}

func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 443} }

// dial returns the client end of a new connection to the server.
func (l *pipeListener) dial() (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func TestServesSecureWebSocketWithOwnCertificate(t *testing.T) {
	certPath, keyPath, pool := writeTestCertificate(t)
	app, err := NewApp(testConfig())
	if err != nil {
		t.Fatal(err)
	}

	// The exact server main() builds for TLS_CERT_FILE / TLS_KEY_FILE.
	listener := newPipeListener()
	server := newTLSServer("", app.Handler())
	go server.ServeTLS(listener, certPath, keyPath)
	t.Cleanup(func() {
		app.Close()
		server.Close()
		listener.Close()
	})

	// tlsDial performs a real TLS handshake and checks the certificate.
	tlsDial := func(clientConfig *tls.Config) (net.Conn, error) {
		raw, err := listener.dial()
		if err != nil {
			return nil, err
		}
		clientConfig.ServerName = "127.0.0.1"
		conn := tls.Client(raw, clientConfig)
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		if err := conn.Handshake(); err != nil {
			raw.Close()
			return nil, err
		}
		conn.SetDeadline(time.Time{})
		return conn, nil
	}

	// 1. A client that trusts our certificate gets an encrypted WebSocket.
	var negotiated uint16
	dialer := websocket.Dialer{
		HandshakeTimeout: 5 * time.Second,
		NetDialTLSContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			conn, err := tlsDial(&tls.Config{RootCAs: pool})
			if err == nil {
				negotiated = conn.(*tls.Conn).ConnectionState().Version
			}
			return conn, err
		},
	}
	conn, _, err := dialer.Dial("wss://127.0.0.1/ws", nil)
	if err != nil {
		t.Fatalf("wss:// connection failed: %v", err)
	}
	if negotiated < tls.VersionTLS12 {
		t.Fatalf("negotiated an old TLS version: %x", negotiated)
	}
	p := newPeer(t, conn)
	p.send("create_room", "room1", nil)
	p.expect("room_created")

	// 2. A client that does NOT trust the certificate refuses to connect.
	if c, err := tlsDial(&tls.Config{RootCAs: x509.NewCertPool()}); err == nil {
		c.Close()
		t.Fatal("handshake succeeded without trusting the certificate")
	}

	// 3. Old TLS versions are refused by the server.
	if c, err := tlsDial(&tls.Config{RootCAs: pool, MaxVersion: tls.VersionTLS11}); err == nil {
		c.Close()
		t.Fatal("TLS 1.1 was accepted")
	}

	// 4. Speaking plain HTTP to the TLS server gets no WebSocket.
	raw, err := listener.dial()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetDeadline(time.Now().Add(3 * time.Second))
	const crlf = string(rune(13)) + string(rune(10))
	fmt.Fprint(raw, "GET /ws HTTP/1.1"+crlf+"Host: 127.0.0.1"+crlf+"Upgrade: websocket"+crlf+"Connection: Upgrade"+crlf+crlf)
	reply := make([]byte, 64)
	n, _ := raw.Read(reply)
	if strings.Contains(string(reply[:n]), "101") {
		t.Fatal("plain ws:// was upgraded on the TLS server")
	}
}

// ---- TURN relay -----------------------------------------------------------

func relayConfig(t *testing.T) Config {
	cfg := testConfig()
	cfg.TurnPublicIP = "127.0.0.1"
	cfg.TurnHost = "127.0.0.1"
	cfg.TurnPort = freePort(t, "udp")
	cfg.TurnRealm = "ghostmesh"
	cfg.TurnSecret = "test-secret"
	cfg.TurnMinPort, cfg.TurnMaxPort = 50100, 50160
	cfg.TurnCredentialTTL = time.Hour
	cfg.TurnAllowPrivatePeers = true // the test runs entirely on 127.0.0.1
	return cfg
}

func turnClient(t *testing.T, cfg Config, username, password string) (*turn.Client, net.PacketConn) {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.TurnPort))
	client, err := turn.NewClient(&turn.ClientConfig{
		STUNServerAddr: address,
		TURNServerAddr: address,
		Conn:           conn,
		Username:       username,
		Password:       password,
		Realm:          cfg.TurnRealm,
		LoggerFactory:  logging.NewDefaultLoggerFactory(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Listen(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.Close()
		conn.Close()
	})
	return client, conn
}

func TestRoomMessagesCarryRelayCredentials(t *testing.T) {
	cfg := relayConfig(t)
	_, url := startApp(t, cfg)

	host := dial(t, url)
	host.send("create_room", "room1", nil)
	var ready struct {
		ICEServers []ICEServer `json:"iceServers"`
	}
	if err := json.Unmarshal(host.expect("room_created").Payload, &ready); err != nil {
		t.Fatal(err)
	}
	if len(ready.ICEServers) != 2 {
		t.Fatalf("expected a STUN and a TURN entry, got %+v", ready.ICEServers)
	}
	turnEntry := ready.ICEServers[1]
	if !strings.HasPrefix(turnEntry.URLs[0], "turn:127.0.0.1:") || turnEntry.Username == "" || turnEntry.Credential == "" {
		t.Fatalf("TURN entry incomplete: %+v", turnEntry)
	}

	phone := dial(t, url)
	phone.send("join_room", "room1", legacyInside)
	if !strings.Contains(string(phone.expect("room_joined").Payload), "iceServers") {
		t.Fatal("the phone was not given relay credentials")
	}
}

func TestRelayCarriesDataBetweenTwoDevices(t *testing.T) {
	cfg := relayConfig(t)
	app, _ := startApp(t, cfg)

	servers := app.iceServers("peer_test")
	client, _ := turnClient(t, cfg, servers[1].Username, servers[1].Credential)

	// STUN: "what is my public address?"
	if _, err := client.SendBindingRequest(); err != nil {
		t.Fatalf("STUN request failed: %v", err)
	}

	// TURN: ask the relay for an address.
	relayed, err := client.Allocate()
	if err != nil {
		t.Fatalf("allocation with valid credentials failed: %v", err)
	}
	defer relayed.Close()
	relayAddr := relayed.LocalAddr().(*net.UDPAddr)
	if relayAddr.Port < cfg.TurnMinPort || relayAddr.Port > cfg.TurnMaxPort {
		t.Fatalf("relay port %d is outside %d-%d", relayAddr.Port, cfg.TurnMinPort, cfg.TurnMaxPort)
	}

	// The "other device": a plain UDP socket.
	other, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	// Device A -> relay -> other device.
	if _, err := relayed.WriteTo([]byte("hello from A"), other.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1500)
	other.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, from, err := other.ReadFrom(buf)
	if err != nil {
		t.Fatalf("nothing came through the relay: %v", err)
	}
	if string(buf[:n]) != "hello from A" {
		t.Fatalf("relay changed the data: %q", buf[:n])
	}
	if from.(*net.UDPAddr).Port != relayAddr.Port {
		t.Fatalf("data did not come from the relay address: %v", from)
	}

	// Other device -> relay -> device A.
	if _, err := other.WriteTo([]byte("hello from B"), relayAddr); err != nil {
		t.Fatal(err)
	}
	relayed.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, _, err = relayed.ReadFrom(buf)
	if err != nil {
		t.Fatalf("reply did not come back through the relay: %v", err)
	}
	if string(buf[:n]) != "hello from B" {
		t.Fatalf("relay changed the reply: %q", buf[:n])
	}
}

func TestRelayRefusesWrongPassword(t *testing.T) {
	cfg := relayConfig(t)
	app, _ := startApp(t, cfg)
	servers := app.iceServers("peer_test")

	client, _ := turnClient(t, cfg, servers[1].Username, "wrong-password")
	if conn, err := client.Allocate(); err == nil {
		conn.Close()
		t.Fatal("relay accepted a wrong password")
	}

	// A password signed with a different secret (someone inventing their own).
	username, password, _ := turn.GenerateLongTermTURNRESTCredentials("not-the-secret", "peer_x", time.Hour)
	client, _ = turnClient(t, cfg, username, password)
	if conn, err := client.Allocate(); err == nil {
		conn.Close()
		t.Fatal("relay accepted a forged credential")
	}
}

func TestRelayRefusesExpiredPassword(t *testing.T) {
	cfg := relayConfig(t)
	startApp(t, cfg)

	// Signed with the right secret, but its time ran out a minute ago.
	username, password, err := turn.GenerateLongTermTURNRESTCredentials(cfg.TurnSecret, "peer_x", -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	client, _ := turnClient(t, cfg, username, password)
	if conn, err := client.Allocate(); err == nil {
		conn.Close()
		t.Fatal("relay accepted an expired password")
	}
}

func TestRelayWillNotReachPrivateAddresses(t *testing.T) {
	blocked := peerFilter(false)
	for _, ip := range []string{"127.0.0.1", "10.0.0.5", "192.168.1.10", "172.16.4.4", "169.254.1.1", "0.0.0.0"} {
		if blocked(nil, net.ParseIP(ip)) {
			t.Fatalf("relay would forward to private address %s", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "203.0.113.9"} {
		if !blocked(nil, net.ParseIP(ip)) {
			t.Fatalf("relay refused public address %s", ip)
		}
	}
	if !peerFilter(true)(nil, net.ParseIP("127.0.0.1")) {
		t.Fatal("TURN_ALLOW_PRIVATE_PEERS did not allow a private address")
	}
}

// ---- configuration --------------------------------------------------------

func TestConfigRejectsBadSettings(t *testing.T) {
	cases := map[string]map[string]string{
		"unknown zk mode":   {"ZK_MODE": "maybe"},
		"cert without key":  {"TLS_CERT_FILE": "cert.pem"},
		"turn ip not an ip": {"TURN_PUBLIC_IP": "my-server"},
		"turn range upside": {"TURN_PUBLIC_IP": "203.0.113.9", "TURN_MIN_PORT": "50000", "TURN_MAX_PORT": "49000"},
		"not a number":      {"MAX_ROOMS": "lots"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			for key, value := range env {
				t.Setenv(key, value)
			}
			if _, err := LoadConfig(); err == nil {
				t.Fatalf("bad setting accepted: %v", env)
			}
		})
	}
}

func TestConfigDefaults(t *testing.T) {
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8080" || cfg.ZKMode != zkModeDev || cfg.TLSEnabled() || cfg.TurnPublicIP != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	t.Setenv("TURN_PUBLIC_IP", "203.0.113.9")
	t.Setenv("DOMAIN", "signal.example.com")
	cfg, err = LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TurnHost != "signal.example.com" || len(cfg.TurnSecret) < 32 || !cfg.TLSEnabled() {
		t.Fatalf("relay defaults wrong: host=%q secretLen=%d", cfg.TurnHost, len(cfg.TurnSecret))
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
	ccs, err := CompileCircuit()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pk, vk, err := groth16.Setup(ccs)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	prove := func(lat, lon float64, area Area, nonce *big.Int) ([]byte, error) {
		return ProveLocation(ccs, pk, lat, lon, area, nonce)
	}
	return pk, vk, prove
}

func TestProofInsideAreaVerifies(t *testing.T) {
	_, vk, prove := circuitSetup(t)
	nonce, _ := NewNonce()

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
	nonce, _ := NewNonce()

	if _, err := prove(outsideLat, outsideLon, campus, nonce); err == nil {
		t.Fatal("a point outside the area produced a proof")
	}
}

func TestProofIsBoundToItsNonce(t *testing.T) {
	_, vk, prove := circuitSetup(t)
	nonce, _ := NewNonce()
	otherNonce, _ := NewNonce()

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
	nonce, _ := NewNonce()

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
	nonce, _ := NewNonce()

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
	nonce, _ := NewNonce()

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
	nonce, _ := NewNonce()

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
	nonce, _ := NewNonce()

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

	nonce, _ := NewNonce()
	proof, err := ProveLocation(testCCS, pk, insideLat, insideLon, campus, nonce)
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
