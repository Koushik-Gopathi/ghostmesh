// GhostMesh backend.
//
// One program that does four jobs:
//
//	signaling   introduces the laptop and the phone
//	location    checks zero-knowledge location proofs
//	relay       forwards traffic when direct fails (TURN)
//	protection  rate limits and connection caps
//
// The whole server is this one file, in sections. Search for "====" to jump:
//
//	STARTING UP, CONFIGURATION, THE APP, ROOMS, CONNECTIONS, RATE LIMITING,
//	LOCATION PROOF (server side, then the circuit), TURN RELAY, TOOLS
//
// Everything is kept in memory. Nothing about rooms, devices or files is
// written to disk.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/consensys/gnark-crypto/ecc"
	"github.com/consensys/gnark/backend/groth16"
	"github.com/consensys/gnark/constraint"
	"github.com/consensys/gnark/frontend"
	"github.com/consensys/gnark/frontend/cs/r1cs"
	"github.com/consensys/gnark/logger"
	"github.com/gorilla/websocket"
	"github.com/pion/logging"
	"github.com/pion/turn/v4"
	"golang.org/x/crypto/acme/autocert"
	"golang.org/x/time/rate"
)

// ============================================================================
// STARTING UP: commands, web servers and TLS
// ============================================================================

// main picks what to do from the first word after the program name:
//
//	go run .            start the server
//	go run . zksetup    create the location circuit's key files (once)
//	go run . zkprove    make a location proof by hand, for testing
func main() {
	logger.Disable() // silence the ZK library's own debug output

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "zksetup":
			runZKSetup(os.Args[2:])
		case "zkprove":
			runZKProve(os.Args[2:])
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q. Use zksetup, zkprove, or no command to start the server.\n", os.Args[1])
			os.Exit(2)
		}
		return
	}
	runServer()
}

// runServer starts everything and waits for Ctrl+C.
func runServer() {
	cfg, err := LoadConfig()
	if err != nil {
		log.Fatalf("[CONFIG] %v", err)
	}

	app, err := NewApp(cfg)
	if err != nil {
		log.Fatalf("[START] %v", err)
	}
	defer app.Close()

	servers := startServers(cfg, app.Handler())
	logStartup(cfg, app)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("[SYSTEM] Shutting down...")

	// Close the WebSockets first: http.Server.Shutdown does not do that itself.
	app.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, server := range servers {
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("[SYSTEM] Forced shutdown of %s: %v", server.Addr, err)
		}
	}
	log.Println("[SYSTEM] Stopped. All rooms and connections are closed.")
}

func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

// newTLSServer is newServer plus the TLS rules: nothing older than TLS 1.2.
func newTLSServer(addr string, handler http.Handler) *http.Server {
	server := newServer(addr, handler)
	server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return server
}

func serve(name string, run func() error) {
	go func() {
		if err := run(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[FATAL] %s: %v", name, err)
		}
	}()
}

// startServers picks one of three ways to listen:
//
//  1. DOMAIN set: get a free Let's Encrypt certificate automatically and
//     serve https:// and wss:// on port 443. Port 80 answers the certificate
//     checks and redirects everything else to https.
//  2. TLS_CERT_FILE and TLS_KEY_FILE set: serve TLS with your own certificate.
//  3. Neither: plain http:// and ws:// on PORT. Use this on localhost, or
//     behind a reverse proxy (Caddy, nginx) that handles TLS for you.
func startServers(cfg Config, handler http.Handler) []*http.Server {
	switch {
	case cfg.Domain != "":
		certs := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(cfg.Domain),
			Cache:      autocert.DirCache(cfg.CertCacheDir),
		}
		secure := newTLSServer(":443", handler)
		secure.TLSConfig = certs.TLSConfig()
		secure.TLSConfig.MinVersion = tls.VersionTLS12
		serve("https", func() error { return secure.ListenAndServeTLS("", "") })

		// nil fallback: anything that is not a certificate check is redirected.
		plain := newServer(":80", certs.HTTPHandler(nil))
		serve("http redirect", plain.ListenAndServe)
		return []*http.Server{secure, plain}

	case cfg.TLSCertFile != "":
		secure := newTLSServer(":"+cfg.Port, handler)
		serve("https", func() error { return secure.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile) })
		return []*http.Server{secure}

	default:
		plain := newServer(":"+cfg.Port, handler)
		serve("http", plain.ListenAndServe)
		return []*http.Server{plain}
	}
}

func logStartup(cfg Config, app *App) {
	log.Println("GhostMesh backend ready")
	switch {
	case cfg.Domain != "":
		log.Printf("  Clients connect to : wss://%s/ws  (automatic certificate)", cfg.Domain)
	case cfg.TLSCertFile != "":
		log.Printf("  Clients connect to : wss://<this-host>:%s/ws", cfg.Port)
	default:
		log.Printf("  Clients connect to : ws://<this-host>:%s/ws  (no TLS: local use or behind a proxy)", cfg.Port)
	}

	if app.relay != nil {
		log.Printf("  TURN relay         : on, %s:%d/udp, relay ports %d-%d/udp", cfg.TurnHost, cfg.TurnPort, cfg.TurnMinPort, cfg.TurnMaxPort)
	} else {
		log.Println("  TURN relay         : OFF (set TURN_PUBLIC_IP to enable). Strict networks will fail to connect.")
	}

	switch {
	case cfg.ZKMode == zkModeEnforce:
		log.Println("  Location proof     : ENFORCED. Every join needs a valid Groth16 proof.")
	case app.verifier != nil:
		log.Println("  Location proof     : DEV MODE. Real proofs are verified, but the old placeholder is still accepted.")
		log.Println("                       This is NOT secure. Set ZK_MODE=enforce for real use.")
	default:
		log.Println("  Location proof     : DEV MODE, no verifying key found. Only the placeholder check runs.")
		log.Println("                       This is NOT secure. Run `go run . zksetup`, then set ZK_MODE=enforce.")
	}
	log.Println("  Storage            : memory only. Nothing about rooms or files is written to disk.")
}

// ============================================================================
// CONFIGURATION
// ============================================================================

// Config is every setting the server reads. All of it comes from environment
// variables, so the same program runs on a laptop and on a VPS unchanged.
// See .env.example for the full list with explanations.
type Config struct {
	// --- Web server ---
	Port           string   // PORT: where to listen for plain HTTP. Default 8080
	AllowedOrigins []string // ALLOWED_ORIGINS: websites allowed to connect. Empty = any
	TrustProxy     bool     // TRUST_PROXY: read the client IP from X-Forwarded-For

	// --- TLS (https:// and wss://) ---
	Domain       string // DOMAIN: get a free certificate automatically for this name
	TLSCertFile  string // TLS_CERT_FILE and TLS_KEY_FILE: use your own certificate
	TLSKeyFile   string
	CertCacheDir string // CERT_CACHE_DIR: where automatic certificates are kept

	// --- Location proof ---
	ZKMode         string // ZK_MODE: "dev" or "enforce"
	ZKVerifyingKey string // ZK_VKEY_PATH: the circuit's verifying key file

	// --- TURN relay ---
	TurnPublicIP          string // TURN_PUBLIC_IP: this machine's public IP. Empty = relay off
	TurnHost              string // TURN_HOST: name or IP clients use to reach the relay
	TurnPort              int    // TURN_PORT: UDP port. Default 3478
	TurnRealm             string // TURN_REALM
	TurnSecret            string // TURN_SECRET: signs the temporary passwords
	TurnMinPort           int    // TURN_MIN_PORT..TURN_MAX_PORT: UDP ports used for relaying
	TurnMaxPort           int
	TurnCredentialTTL     time.Duration // TURN_CREDENTIAL_TTL: how long a password works
	TurnAllowPrivatePeers bool          // TURN_ALLOW_PRIVATE_PEERS: only for testing on one network

	Limits Limits
}

// Limits protect the server from abuse and from accidents.
type Limits struct {
	MaxRooms          int // most rooms open at once
	MaxConnsPerIP     int // most connections one IP address may hold open
	ConnsPerMinute    int // new connections per IP per minute
	CreatesPerMinute  int // rooms created per IP per minute
	JoinsPerMinute    int // join attempts per IP per minute (stops guessing room IDs)
	MessagesPerSecond int // messages per connection per second
}

const (
	zkModeDev     = "dev"
	zkModeEnforce = "enforce"
)

func envString(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return 0, fmt.Errorf("%s must be a whole number, got %q", key, raw)
	}
	return value, nil
}

func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// LoadConfig reads the environment and refuses to start on a bad setting.
// Failing loudly at startup beats misbehaving quietly later.
func LoadConfig() (Config, error) {
	cfg := Config{
		Port:           envString("PORT", "8080"),
		TrustProxy:     envBool("TRUST_PROXY"),
		Domain:         envString("DOMAIN", ""),
		TLSCertFile:    envString("TLS_CERT_FILE", ""),
		TLSKeyFile:     envString("TLS_KEY_FILE", ""),
		CertCacheDir:   envString("CERT_CACHE_DIR", "certs"),
		ZKMode:         strings.ToLower(envString("ZK_MODE", zkModeDev)),
		ZKVerifyingKey: envString("ZK_VKEY_PATH", "zk/geofence.vk"),
		TurnPublicIP:   envString("TURN_PUBLIC_IP", ""),
		TurnRealm:      envString("TURN_REALM", "ghostmesh"),
		TurnSecret:     envString("TURN_SECRET", ""),

		TurnAllowPrivatePeers: envBool("TURN_ALLOW_PRIVATE_PEERS"),
	}

	for _, origin := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, origin)
		}
	}

	var err error
	read := func(key string, fallback int) int {
		if err != nil {
			return 0
		}
		var value int
		value, err = envInt(key, fallback)
		return value
	}
	cfg.TurnPort = read("TURN_PORT", 3478)
	cfg.TurnMinPort = read("TURN_MIN_PORT", 49160)
	cfg.TurnMaxPort = read("TURN_MAX_PORT", 49200)
	ttlMinutes := read("TURN_CREDENTIAL_TTL_MINUTES", 60)
	cfg.Limits = Limits{
		MaxRooms:          read("MAX_ROOMS", 10000),
		MaxConnsPerIP:     read("MAX_CONNS_PER_IP", 20),
		ConnsPerMinute:    read("CONNS_PER_MINUTE", 60),
		CreatesPerMinute:  read("CREATES_PER_MINUTE", 20),
		JoinsPerMinute:    read("JOINS_PER_MINUTE", 30),
		MessagesPerSecond: read("MESSAGES_PER_SECOND", 50),
	}
	if err != nil {
		return Config{}, err
	}
	cfg.TurnCredentialTTL = time.Duration(ttlMinutes) * time.Minute

	if cfg.ZKMode != zkModeDev && cfg.ZKMode != zkModeEnforce {
		return Config{}, fmt.Errorf("ZK_MODE must be %q or %q, got %q", zkModeDev, zkModeEnforce, cfg.ZKMode)
	}
	if (cfg.TLSCertFile == "") != (cfg.TLSKeyFile == "") {
		return Config{}, errors.New("set both TLS_CERT_FILE and TLS_KEY_FILE, or neither")
	}

	if cfg.TurnPublicIP != "" {
		if net.ParseIP(cfg.TurnPublicIP) == nil {
			return Config{}, fmt.Errorf("TURN_PUBLIC_IP must be an IP address, got %q", cfg.TurnPublicIP)
		}
		if cfg.TurnMinPort > cfg.TurnMaxPort || cfg.TurnMaxPort > 65535 || cfg.TurnMinPort < 1024 {
			return Config{}, errors.New("TURN_MIN_PORT and TURN_MAX_PORT must be a range between 1024 and 65535")
		}
		// Clients need a name or address to reach the relay.
		cfg.TurnHost = envString("TURN_HOST", cfg.Domain)
		if cfg.TurnHost == "" {
			cfg.TurnHost = cfg.TurnPublicIP
		}
		// No secret given: make a random one. Passwords are signed and checked
		// by this same process, so nobody else needs to know it.
		if cfg.TurnSecret == "" {
			buf := make([]byte, 32)
			if _, err := rand.Read(buf); err != nil {
				return Config{}, err
			}
			cfg.TurnSecret = hex.EncodeToString(buf)
		}
	}

	return cfg, nil
}

// TLSEnabled reports whether the server speaks https:// and wss:// itself.
func (c Config) TLSEnabled() bool {
	return c.Domain != "" || c.TLSCertFile != ""
}

// ============================================================================
// THE APP: wiring, HTTP routes, origin check
// ============================================================================

// App is the whole server: rooms, limits, the proof verifier and the relay.
// Building it separately from main() lets the tests start a real one.
type App struct {
	cfg      Config
	hub      *RoomHub
	verifier *Verifier // nil when no verifying key is available (dev mode only)
	relay    *Relay    // nil when the TURN relay is off
	upgrader websocket.Upgrader

	connRate   *keyedLimiter
	createRate *keyedLimiter
	joinRate   *keyedLimiter
	conns      *connCounter

	stopBackground context.CancelFunc
}

func NewApp(cfg Config) (*App, error) {
	app := &App{
		cfg:        cfg,
		hub:        NewRoomHub(cfg.Limits.MaxRooms),
		connRate:   newPerMinuteLimiter(cfg.Limits.ConnsPerMinute),
		createRate: newPerMinuteLimiter(cfg.Limits.CreatesPerMinute),
		joinRate:   newPerMinuteLimiter(cfg.Limits.JoinsPerMinute),
		conns:      newConnCounter(cfg.Limits.MaxConnsPerIP),
	}
	app.upgrader = websocket.Upgrader{
		ReadBufferSize:  32 * 1024,
		WriteBufferSize: 32 * 1024,
		CheckOrigin:     app.checkOrigin,
	}

	// The verifying key is required when enforcing, optional in dev.
	verifier, err := LoadVerifier(cfg.ZKVerifyingKey)
	switch {
	case err == nil:
		app.verifier = verifier
	case cfg.ZKMode == zkModeEnforce:
		return nil, fmt.Errorf("ZK_MODE=enforce needs the verifying key at %s (run: go run . zksetup): %w", cfg.ZKVerifyingKey, err)
	case !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("load verifying key: %w", err)
	}

	if cfg.TurnPublicIP != "" {
		relay, err := StartRelay(cfg)
		if err != nil {
			return nil, err
		}
		app.relay = relay
	}

	ctx, cancel := context.WithCancel(context.Background())
	app.stopBackground = cancel
	go app.hub.runCleanup(ctx)
	go app.forgetOldLimits(ctx)
	return app, nil
}

// forgetOldLimits stops the per-IP limit tables from growing forever.
func (a *App) forgetOldLimits(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.connRate.forget(10 * time.Minute)
			a.createRate.forget(10 * time.Minute)
			a.joinRate.forget(10 * time.Minute)
		}
	}
}

// checkOrigin decides which websites may open a WebSocket to this server.
//
// With ALLOWED_ORIGINS unset every origin is allowed, which is what you want
// on localhost. Native apps send no Origin header and are always allowed: the
// Origin check only protects against other websites.
func (a *App) checkOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || len(a.cfg.AllowedOrigins) == 0 {
		return true
	}
	for _, allowed := range a.cfg.AllowedOrigins {
		if allowed == origin {
			return true
		}
	}
	return false
}

// iceServers returns the STUN/TURN list for one client, or nil when the
// relay is off (clients then fall back to their own public STUN server).
func (a *App) iceServers(clientID string) []ICEServer {
	if a.relay == nil {
		return nil
	}
	servers, err := a.relay.ICEServers(clientID)
	if err != nil {
		log.Printf("[TURN] could not create credentials: %v", err)
		return nil
	}
	return servers
}

// Handler returns the HTTP routes: /ws for clients, /healthz for monitoring.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", a.serveWS)
	mux.HandleFunc("/healthz", a.serveHealth)
	return mux
}

func (a *App) serveHealth(w http.ResponseWriter, _ *http.Request) {
	rooms, clients := a.hub.Counts()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{
		"status":       "ok",
		"mode":         "stateless_ram",
		"active_rooms": rooms,
		"connections":  clients,
		"zk_mode":      a.cfg.ZKMode,
		"turn_relay":   a.relay != nil,
	})
}

func (a *App) serveWS(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r, a.cfg.TrustProxy)

	// Refuse before upgrading: a refused request costs almost nothing.
	if !a.connRate.Allow(ip) {
		http.Error(w, "too many connections, slow down", http.StatusTooManyRequests)
		return
	}
	if !a.conns.Acquire(ip) {
		http.Error(w, "too many open connections from this address", http.StatusTooManyRequests)
		return
	}

	conn, err := a.upgrader.Upgrade(w, r, nil)
	if err != nil {
		a.conns.Release(ip)
		log.Println("[ERR] Upgrade failed:", err)
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	perSecond := a.cfg.Limits.MessagesPerSecond
	client := &Client{
		ID:       newID(),
		IP:       ip,
		Conn:     conn,
		SendChan: make(chan []byte, 256),
		app:      a,
		ctx:      ctx,
		cancel:   cancel,
		// Twice the per-second rate may arrive at once: WebRTC sends its
		// ICE candidates in a burst.
		limiter: rate.NewLimiter(rate.Limit(perSecond), perSecond*2),
	}
	a.hub.register(client)

	go client.writePump()
	go client.readPump()
}

// Close stops background work, drops every connection and stops the relay.
func (a *App) Close() {
	a.stopBackground()
	a.hub.closeAll()
	if a.relay != nil {
		a.relay.Close()
	}
}

// ============================================================================
// ROOMS: who is in which room, and passing messages between them
// ============================================================================

const (
	// A room waiting for a second device is removed after this long.
	roomTTL         = 10 * time.Minute
	cleanupInterval = 1 * time.Minute
)

// Room IDs come from clients, so only accept a safe, predictable shape.
// The mobile app's QR scanner uses the same rule.
var roomIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)

// Errors a client can cause. The text is shown to the user, so keep it plain.
var (
	errRoomNotFound = errors.New("room does not exist or expired")
	errRoomFull     = errors.New("room is full (max 2 peers)")
	errRoomExists   = errors.New("room already exists")
	errAlreadyIn    = errors.New("this connection is already in a room")
	errBadRoomID    = errors.New("invalid room id: use 4 to 64 letters, digits, '-' or '_'")
	errServerFull   = errors.New("the server is at capacity, try again shortly")
)

// Envelope is the one JSON shape every message uses, in both directions.
type Envelope struct {
	Type     string          `json:"type"`
	RoomID   string          `json:"roomId"`
	SenderID string          `json:"senderId"`
	Payload  json.RawMessage `json:"payload,omitempty"`
}

// envelope builds a server-to-client message.
func envelope(msgType, roomID string, payload any) []byte {
	env := Envelope{Type: msgType, RoomID: roomID, SenderID: "server"}
	if payload != nil {
		if raw, err := json.Marshal(payload); err == nil {
			env.Payload = raw
		}
	}
	out, _ := json.Marshal(env)
	return out
}

// RoomSession is one room: the laptop that made it, and the phone that joined.
type RoomSession struct {
	ID   string
	Host *Client
	Peer *Client

	// Area is where a joining device must prove it is. nil means the room has
	// no location gate.
	Area *Area

	CreatedAt time.Time
	// WaitingSince is when the room last became empty of a peer: at creation,
	// and again each time a peer leaves. Expiry counts from here, so a room
	// that was in use gets a fresh waiting period.
	WaitingSince time.Time
}

// RoomHub holds every room and every connection. All of it lives in memory:
// nothing here is ever written to disk.
type RoomHub struct {
	sync.RWMutex
	Rooms    map[string]*RoomSession
	clients  map[*Client]struct{}
	maxRooms int
}

func NewRoomHub(maxRooms int) *RoomHub {
	return &RoomHub{
		Rooms:    make(map[string]*RoomSession),
		clients:  make(map[*Client]struct{}),
		maxRooms: maxRooms,
	}
}

func (h *RoomHub) register(c *Client) {
	h.Lock()
	h.clients[c] = struct{}{}
	h.Unlock()
}

// Counts reports how many rooms and connections are open right now.
func (h *RoomHub) Counts() (rooms, clients int) {
	h.RLock()
	defer h.RUnlock()
	return len(h.Rooms), len(h.clients)
}

func (h *RoomHub) CreateRoom(roomID string, host *Client, area *Area) error {
	if !roomIDPattern.MatchString(roomID) {
		return errBadRoomID
	}

	h.Lock()
	defer h.Unlock()

	if host.RoomID != "" {
		return errAlreadyIn
	}
	if _, exists := h.Rooms[roomID]; exists {
		return errRoomExists
	}
	if len(h.Rooms) >= h.maxRooms {
		return errServerFull
	}

	now := time.Now()
	h.Rooms[roomID] = &RoomSession{
		ID:           roomID,
		Host:         host,
		Area:         area,
		CreatedAt:    now,
		WaitingSince: now,
	}
	host.RoomID = roomID
	log.Printf("[HUB] Room %s created by %s (location gate: %t)", roomID, host.ID, area != nil)
	return nil
}

// RoomArea reports whether a room exists and what area it requires.
func (h *RoomHub) RoomArea(roomID string) (area *Area, exists bool) {
	if !roomIDPattern.MatchString(roomID) {
		return nil, false
	}
	h.RLock()
	defer h.RUnlock()
	session, exists := h.Rooms[roomID]
	if !exists {
		return nil, false
	}
	return session.Area, true
}

// AdmitPeer puts a device into a room. Call it only AFTER any location proof
// has been verified. joined is the message sent to the device being admitted.
func (h *RoomHub) AdmitPeer(roomID string, peer *Client, joined []byte) error {
	h.Lock()
	defer h.Unlock()

	// The room may have changed while the proof was being checked.
	session, exists := h.Rooms[roomID]
	if !exists || session.Host == nil {
		return errRoomNotFound
	}
	if peer.RoomID != "" {
		return errAlreadyIn
	}
	if session.Peer != nil {
		return errRoomFull
	}

	session.Peer = peer
	peer.RoomID = roomID
	log.Printf("[HUB] Peer %s admitted into room %s", peer.ID, roomID)

	// Tell both sides. The joiner needs a clear "you are in".
	peer.Send(joined)
	session.Host.Send(envelope("peer_joined", roomID, nil))
	return nil
}

// RouteMessage forwards a signaling message to the other device in the
// sender's room.
//
// It deliberately ignores the roomId and senderId written inside the message.
// Those are typed by the client and cannot be trusted. The server knows which
// connection sent it and which room it placed that connection in.
func (h *RoomHub) RouteMessage(sender *Client, raw []byte) {
	h.RLock()
	defer h.RUnlock()

	session, exists := h.Rooms[sender.RoomID]
	if sender.RoomID == "" || !exists {
		return
	}

	switch sender {
	case session.Host:
		if session.Peer != nil {
			session.Peer.Send(raw)
		}
	case session.Peer:
		if session.Host != nil {
			session.Host.Send(raw)
		}
	}
}

// RemoveClient is called when a connection ends.
func (h *RoomHub) RemoveClient(client *Client) {
	if client == nil {
		return
	}

	h.Lock()
	defer h.Unlock()

	delete(h.clients, client)

	roomID := client.RoomID
	client.RoomID = ""
	session, exists := h.Rooms[roomID]
	if roomID == "" || !exists {
		return
	}

	switch client {
	case session.Host:
		// The host owns the room. When the host leaves, the room is gone.
		if session.Peer != nil {
			session.Peer.RoomID = ""
			session.Peer.Send(envelope("peer_left", roomID, map[string]any{
				"message":    "The other device disconnected. The room is closed.",
				"roomClosed": true,
			}))
		}
		delete(h.Rooms, roomID)
		log.Printf("[HUB] Room %s removed: host left", roomID)

	case session.Peer:
		// The room stays open so another device can join.
		session.Peer = nil
		session.WaitingSince = time.Now()
		if session.Host != nil {
			session.Host.Send(envelope("peer_left", roomID, map[string]any{
				"message":    "The other device disconnected.",
				"roomClosed": false,
			}))
		}
		log.Printf("[HUB] Peer %s left room %s", client.ID, roomID)
	}
}

// removeExpiredRooms deletes rooms that have waited longer than roomTTL
// without a second device.
func (h *RoomHub) removeExpiredRooms(now time.Time) {
	h.Lock()
	defer h.Unlock()

	for roomID, session := range h.Rooms {
		if session.Peer != nil || now.Sub(session.WaitingSince) < roomTTL {
			continue
		}
		if session.Host != nil {
			session.Host.RoomID = ""
			session.Host.Send(envelope("room_expired", roomID, map[string]string{
				"message": "Nobody joined in time. Create a new room.",
			}))
		}
		delete(h.Rooms, roomID)
		log.Printf("[HUB] Room %s expired", roomID)
	}
}

// runCleanup removes expired rooms until ctx is cancelled.
func (h *RoomHub) runCleanup(ctx context.Context) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			h.removeExpiredRooms(now)
		}
	}
}

// closeAll ends every connection. Used on shutdown, because http.Server's
// Shutdown does not close WebSocket connections by itself.
func (h *RoomHub) closeAll() {
	h.RLock()
	clients := make([]*Client, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.RUnlock()

	for _, c := range clients {
		c.cancel()
		c.Conn.Close()
	}
}

// ============================================================================
// CONNECTIONS: one per laptop or phone
// ============================================================================

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 64 * 1024

	// A connection that keeps flooding after this many dropped messages is closed.
	maxRateViolations = 200
)

// Client is one WebSocket connection: a laptop or a phone.
type Client struct {
	ID       string
	IP       string
	Conn     *websocket.Conn
	SendChan chan []byte
	app      *App
	ctx      context.Context
	cancel   context.CancelFunc

	// RoomID is the room the SERVER placed this client in. It is only read or
	// written while holding the hub's lock.
	RoomID string

	// These are only touched by this client's read loop, so they need no lock.
	limiter    *rate.Limiter
	violations int
	pending    *challenge // an unanswered location challenge, if any
}

// newID returns a random, unguessable ID such as "peer_9f2c41d07ab3e815".
func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failing means the operating system is broken.
		panic(fmt.Errorf("cannot generate client id: %w", err))
	}
	return "peer_" + hex.EncodeToString(b)
}

// Send queues a message for this client. It never blocks: a client that is
// too slow to keep up has messages dropped instead of stalling the server.
func (c *Client) Send(message []byte) {
	select {
	case c.SendChan <- message:
	default:
		log.Printf("[WARN] Send buffer full for client %s, dropping message", c.ID)
	}
}

func (c *Client) sendError(roomID, msg string) {
	c.Send(envelope("error", roomID, map[string]string{"message": msg}))
}

// allowMessage applies the per-connection message limit.
func (c *Client) allowMessage() bool {
	if c.limiter.Allow() {
		return true
	}
	c.violations++
	if c.violations == 1 || c.violations%50 == 0 {
		c.sendError("", "too many messages, slow down")
	}
	return false
}

func (c *Client) readPump() {
	defer func() {
		c.cancel()
		c.app.hub.RemoveClient(c)
		c.app.conns.Release(c.IP)
		c.Conn.Close()
	}()

	c.Conn.SetReadLimit(maxMessageSize)
	c.Conn.SetReadDeadline(time.Now().Add(pongWait))
	c.Conn.SetPongHandler(func(string) error {
		c.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, message, err := c.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("[ERR] Client %s read error: %v", c.ID, err)
			}
			return
		}

		if !c.allowMessage() {
			if c.violations > maxRateViolations {
				log.Printf("[LIMIT] Closing %s (%s): message flood", c.ID, c.IP)
				return
			}
			continue
		}

		var env Envelope
		if err := json.Unmarshal(message, &env); err != nil {
			log.Printf("[ERR] Client %s sent invalid JSON: %v", c.ID, err)
			continue
		}

		switch env.Type {
		case "create_room":
			c.handleCreate(env)
		case "join_room":
			c.handleJoin(env)
		case "proof":
			c.handleProof(env)
		case "offer", "answer", "ice_candidate":
			c.app.hub.RouteMessage(c, message)
		default:
			log.Printf("[WARN] Client %s sent unknown message type %q", c.ID, env.Type)
		}
	}
}

// roomReady is the payload a device gets once it is in a room. It carries the
// STUN/TURN servers to use, including a temporary TURN password.
func (c *Client) roomReady() map[string]any {
	payload := map[string]any{"status": "ready"}
	if servers := c.app.iceServers(c.ID); servers != nil {
		payload["iceServers"] = servers
	}
	return payload
}

func (c *Client) handleCreate(env Envelope) {
	if !c.app.createRate.Allow(c.IP) {
		c.sendError(env.RoomID, "too many rooms created, wait a minute")
		return
	}

	var request struct {
		Area *Area `json:"area"`
	}
	if len(env.Payload) > 0 {
		// A payload that is not an object simply has no area.
		_ = json.Unmarshal(env.Payload, &request)
	}
	if request.Area != nil {
		if err := request.Area.Validate(); err != nil {
			c.sendError(env.RoomID, "invalid area: "+err.Error())
			return
		}
	}
	if c.app.cfg.ZKMode == zkModeEnforce && request.Area == nil {
		c.sendError(env.RoomID, "this server requires an area: send payload.area with minLat, maxLat, minLon, maxLon")
		return
	}

	if err := c.app.hub.CreateRoom(env.RoomID, c, request.Area); err != nil {
		c.sendError(env.RoomID, err.Error())
		return
	}
	c.Send(envelope("room_created", env.RoomID, c.roomReady()))
}

// handleJoin starts a join. Depending on the room and the server's mode it
// either admits the device, or answers with a location challenge.
func (c *Client) handleJoin(env Envelope) {
	// Limiting attempts per IP is what stops someone guessing room IDs.
	if !c.app.joinRate.Allow(c.IP) {
		c.sendError(env.RoomID, "too many join attempts, wait a minute")
		return
	}

	area, exists := c.app.hub.RoomArea(env.RoomID)
	if !exists {
		c.sendError(env.RoomID, errRoomNotFound.Error())
		return
	}

	enforce := c.app.cfg.ZKMode == zkModeEnforce
	hasLegacy, legacyErr := checkLegacyProof(env.Payload)

	// Old placeholder proof: accepted in dev mode only.
	if hasLegacy {
		if enforce {
			c.sendError(env.RoomID, "this server requires a real location proof: send join_room without a payload and answer the challenge")
			return
		}
		if legacyErr != nil {
			c.sendError(env.RoomID, "zk-snark verification failed: "+legacyErr.Error())
			return
		}
		c.admit(env.RoomID)
		return
	}

	// No location gate on this room. (Never reached when enforcing: such rooms
	// cannot be created then.)
	if area == nil {
		c.admit(env.RoomID)
		return
	}

	// Real proof required: send a challenge.
	if c.app.verifier == nil {
		c.sendError(env.RoomID, "real location proofs are not set up on this server (missing verifying key)")
		return
	}
	nonce, err := NewNonce()
	if err != nil {
		c.sendError(env.RoomID, "could not create a challenge, try again")
		return
	}
	c.pending = &challenge{roomID: env.RoomID, nonce: nonce, area: *area, expires: time.Now().Add(challengeTTL)}
	c.Send(envelope("challenge", env.RoomID, map[string]any{
		"nonce":     nonce.String(),
		"area":      area,
		"expiresIn": int(challengeTTL.Seconds()),
	}))
}

// handleProof checks the answer to a challenge with real Groth16 verification.
func (c *Client) handleProof(env Envelope) {
	pending := c.pending
	// A challenge works once. Clear it before checking, so a failed or slow
	// attempt can never be retried against the same nonce.
	c.pending = nil

	if pending == nil {
		c.sendError(env.RoomID, "no challenge is waiting: send join_room first")
		return
	}
	if time.Now().After(pending.expires) {
		c.sendError(pending.roomID, "the challenge expired, send join_room again")
		return
	}

	var answer struct {
		Proof string `json:"proof"`
	}
	if err := json.Unmarshal(env.Payload, &answer); err != nil {
		c.sendError(pending.roomID, "zk-snark verification failed: proof payload is malformed")
		return
	}

	// The area and nonce come from the server's memory, never from the phone.
	// This runs without the hub's lock, so a slow check cannot stall other rooms.
	if err := c.app.verifier.Verify(answer.Proof, pending.area, pending.nonce); err != nil {
		log.Printf("[ZK] Proof from %s for room %s rejected: %v", c.ID, pending.roomID, err)
		c.sendError(pending.roomID, "zk-snark verification failed: "+err.Error())
		return
	}
	log.Printf("[ZK] Groth16 proof from %s verified for room %s", c.ID, pending.roomID)
	c.admit(pending.roomID)
}

func (c *Client) admit(roomID string) {
	err := c.app.hub.AdmitPeer(roomID, c, envelope("room_joined", roomID, c.roomReady()))
	if err != nil {
		c.sendError(roomID, err.Error())
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {
		case <-c.ctx.Done():
			return

		case message := <-c.SendChan:
			// One message per WebSocket frame. Writing several JSON objects
			// into the same frame gives the client "{...}{...}", which is not
			// valid JSON and makes it lose messages.
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}

		case <-ticker.C:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// ============================================================================
// RATE LIMITING
// ============================================================================

// A keyedLimiter gives every key (an IP address) its own "token bucket".
//
// Picture a bucket that holds `burst` tokens and refills at a steady rate.
// Every action takes one token. An empty bucket means: slow down.
// This allows short bursts but stops a flood.
type keyedLimiter struct {
	mu      sync.Mutex
	entries map[string]*limiterEntry
	limit   rate.Limit
	burst   int
}

type limiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// newPerMinuteLimiter allows `perMinute` actions per minute per key, with a
// burst of up to a quarter of that at once.
func newPerMinuteLimiter(perMinute int) *keyedLimiter {
	burst := perMinute / 4
	if burst < 3 {
		burst = 3
	}
	return &keyedLimiter{
		entries: make(map[string]*limiterEntry),
		limit:   rate.Limit(float64(perMinute) / 60.0),
		burst:   burst,
	}
}

// Allow reports whether the key may act now, and uses up one token if so.
func (k *keyedLimiter) Allow(key string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	entry, exists := k.entries[key]
	if !exists {
		entry = &limiterEntry{limiter: rate.NewLimiter(k.limit, k.burst)}
		k.entries[key] = entry
	}
	entry.lastSeen = time.Now()
	return entry.limiter.Allow()
}

// forget drops keys not seen for a while, so the map cannot grow forever.
func (k *keyedLimiter) forget(olderThan time.Duration) {
	cutoff := time.Now().Add(-olderThan)
	k.mu.Lock()
	defer k.mu.Unlock()
	for key, entry := range k.entries {
		if entry.lastSeen.Before(cutoff) {
			delete(k.entries, key)
		}
	}
}

// connCounter caps how many connections one IP may hold open at once.
type connCounter struct {
	mu     sync.Mutex
	counts map[string]int
	max    int
}

func newConnCounter(max int) *connCounter {
	return &connCounter{counts: make(map[string]int), max: max}
}

// Acquire takes a slot for this IP. It returns false when the IP is at its cap.
func (c *connCounter) Acquire(ip string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counts[ip] >= c.max {
		return false
	}
	c.counts[ip]++
	return true
}

// Release gives the slot back when the connection ends.
func (c *connCounter) Release(ip string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counts[ip] <= 1 {
		delete(c.counts, ip)
		return
	}
	c.counts[ip]--
}

// clientIP finds who is really connecting.
//
// Behind a reverse proxy (Caddy, nginx, a cloud load balancer) every request
// appears to come from the proxy, and the real address is in X-Forwarded-For.
// That header is easy to fake, so only trust it when the server is told to.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			first := strings.TrimSpace(strings.Split(forwarded, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ============================================================================
// LOCATION PROOF: checking proofs on the server
// ============================================================================

// How long a phone has to answer a challenge, and the largest proof accepted.
const (
	challengeTTL  = 60 * time.Second
	maxProofBytes = 4096
)

// Verifier checks location proofs. It holds only the verifying key, which is
// public. It can check proofs but could never make one.
type Verifier struct {
	vk groth16.VerifyingKey
}

// LoadVerifier reads the verifying key made by `go run . zksetup`.
func LoadVerifier(path string) (*Verifier, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	vk := groth16.NewVerifyingKey(proofCurve)
	if _, err := vk.ReadFrom(file); err != nil {
		return nil, fmt.Errorf("%s is not a valid verifying key: %w", path, err)
	}
	return &Verifier{vk: vk}, nil
}

// Verify runs the real Groth16 check: is this proof valid for this area and
// this nonce? Both come from the server's own memory, never from the phone.
func (v *Verifier) Verify(proofBase64 string, area Area, nonce *big.Int) error {
	if proofBase64 == "" {
		return errors.New("proof is missing")
	}
	if base64.StdEncoding.DecodedLen(len(proofBase64)) > maxProofBytes {
		return errors.New("proof is too large")
	}
	proof, err := base64.StdEncoding.DecodeString(proofBase64)
	if err != nil {
		return errors.New("proof is not valid base64")
	}
	return VerifyLocation(v.vk, proof, area, nonce)
}

// A challenge is the server asking one phone: "prove you are inside this
// area, and mix this random number into your proof". It works once and
// expires quickly, so a proof can never be saved and reused.
type challenge struct {
	roomID  string
	nonce   *big.Int
	area    Area
	expires time.Time
}

// legacyProof is the old placeholder shape the app still sends in dev mode.
type legacyProof struct {
	PublicSignals []string `json:"publicSignals"`
}

// checkLegacyProof is NOT verification. It only reads whether the client
// claims to be inside. It exists so development can continue before phones
// can make real proofs, and it is refused outright when ZK_MODE=enforce.
func checkLegacyProof(raw json.RawMessage) (present bool, err error) {
	if len(raw) == 0 || string(raw) == "null" {
		return false, nil
	}
	var proof legacyProof
	if err := json.Unmarshal(raw, &proof); err != nil || proof.PublicSignals == nil {
		return false, nil
	}
	if len(proof.PublicSignals) == 0 {
		return true, errors.New("proof missing public signals")
	}
	if proof.PublicSignals[0] != "1" {
		return true, errors.New("coordinates fall outside designated geofence boundary")
	}
	return true, nil
}

// ============================================================================
// LOCATION PROOF: the zero-knowledge circuit
// ============================================================================

// The zero-knowledge location circuit.
//
// It proves one statement:
//
//	"I know a latitude and longitude that lie inside this box,
//	 and I made this proof for this exact challenge (nonce)."
//
// The latitude and longitude are PRIVATE: they never leave the prover.
// The box and the nonce are PUBLIC: the server already knows them.
//
// The same code is used by the server (to verify) and by the zkprove tool
// (to make proofs), so the two can never disagree about the circuit.

// proofCurve is the elliptic curve every proof uses.
const proofCurve = ecc.BN254

// Circuits only understand whole, non-negative numbers. So a coordinate in
// degrees becomes "microdegrees, shifted to be positive":
//
//	latitude  17.385044  ->  (17.385044 + 90)  * 1,000,000 = 107385044
//	longitude 78.486671  ->  (78.486671 + 180) * 1,000,000 = 258486671
const (
	microPerDegree = 1_000_000
	latShift       = 90 * microPerDegree
	lonShift       = 180 * microPerDegree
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
	if a.MinLat < -latShift || a.MaxLat > latShift {
		return errors.New("latitude must be between -90 and 90 degrees")
	}
	if a.MinLon < -lonShift || a.MaxLon > lonShift {
		return errors.New("longitude must be between -180 and 180 degrees")
	}
	if a.MinLat >= a.MaxLat || a.MinLon >= a.MaxLon {
		return errors.New("area is empty: min must be smaller than max")
	}
	return nil
}

// Contains reports whether a point (in degrees) lies inside the area.
// The circuit proves exactly this, without revealing the point.
func (a Area) Contains(latDegrees, lonDegrees float64) bool {
	lat, lon := Microdegrees(latDegrees), Microdegrees(lonDegrees)
	return lat >= a.MinLat && lat <= a.MaxLat && lon >= a.MinLon && lon <= a.MaxLon
}

// Microdegrees converts degrees to signed microdegrees.
func Microdegrees(degrees float64) int64 {
	return int64(math.Round(degrees * microPerDegree))
}

// GeofenceCircuit is the statement being proven. gnark reads the struct tags:
// fields tagged "public" are known to the verifier, the rest stay secret.
type GeofenceCircuit struct {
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
func (c *GeofenceCircuit) Define(api frontend.API) error {
	// The point is inside the box.
	api.AssertIsLessOrEqual(c.MinLat, c.Lat)
	api.AssertIsLessOrEqual(c.Lat, c.MaxLat)
	api.AssertIsLessOrEqual(c.MinLon, c.Lon)
	api.AssertIsLessOrEqual(c.Lon, c.MaxLon)

	// Tie the proof to this one challenge. A public input that appears in no
	// rule is not actually bound to the proof, so the nonce must take part in
	// a real constraint. Multiplying it by a private value does that.
	bound := api.Mul(c.Nonce, c.Lat)
	api.AssertIsEqual(bound, api.Mul(c.Lat, c.Nonce))
	return nil
}

// CompileCircuit turns the circuit into the constraint system used for setup,
// proving and verifying. It is deterministic: everyone gets the same result.
func CompileCircuit() (constraint.ConstraintSystem, error) {
	return frontend.Compile(proofCurve.ScalarField(), r1cs.NewBuilder, &GeofenceCircuit{})
}

// NewNonce returns a fresh random challenge that fits in the curve's field.
func NewNonce() (*big.Int, error) {
	buf := make([]byte, 31) // 248 bits: always below the 254-bit field size
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	return new(big.Int).SetBytes(buf), nil
}

func publicAssignment(area Area, nonce *big.Int) GeofenceCircuit {
	return GeofenceCircuit{
		MinLat: area.MinLat + latShift,
		MaxLat: area.MaxLat + latShift,
		MinLon: area.MinLon + lonShift,
		MaxLon: area.MaxLon + lonShift,
		Nonce:  nonce,
	}
}

// ProveLocation makes a proof that the point (in degrees) is inside the area, bound
// to the nonce. It fails if the point is outside: no valid proof exists then.
func ProveLocation(ccs constraint.ConstraintSystem, pk groth16.ProvingKey, latDegrees, lonDegrees float64, area Area, nonce *big.Int) ([]byte, error) {
	assignment := publicAssignment(area, nonce)
	assignment.Lat = Microdegrees(latDegrees) + latShift
	assignment.Lon = Microdegrees(lonDegrees) + lonShift

	witness, err := frontend.NewWitness(&assignment, proofCurve.ScalarField())
	if err != nil {
		return nil, fmt.Errorf("build witness: %w", err)
	}
	proof, err := groth16.Prove(ccs, pk, witness)
	if err != nil {
		return nil, fmt.Errorf("prove: %w", err)
	}
	var out bytes.Buffer
	if _, err := proof.WriteTo(&out); err != nil {
		return nil, fmt.Errorf("encode proof: %w", err)
	}
	return out.Bytes(), nil
}

// VerifyLocation checks a proof against the area and nonce the SERVER holds.
// It returns nil only when the proof is mathematically valid for exactly
// those public values.
func VerifyLocation(vk groth16.VerifyingKey, proofBytes []byte, area Area, nonce *big.Int) error {
	proof := groth16.NewProof(proofCurve)
	if _, err := proof.ReadFrom(bytes.NewReader(proofBytes)); err != nil {
		return errors.New("proof is not in the expected format")
	}

	assignment := publicAssignment(area, nonce)
	publicWitness, err := frontend.NewWitness(&assignment, proofCurve.ScalarField(), frontend.PublicOnly())
	if err != nil {
		return fmt.Errorf("build public witness: %w", err)
	}
	if err := groth16.Verify(proof, vk, publicWitness); err != nil {
		return errors.New("proof is not valid for this area and challenge")
	}
	return nil
}

// ============================================================================
// TURN RELAY
// ============================================================================

// The TURN relay.
//
// Two devices try to connect directly first. On strict networks (college and
// office WiFi, many mobile carriers) that fails. Then both devices send their
// data to this relay, and it forwards each packet to the other side.
//
// The relay is "blind": WebRTC encrypts everything between the two devices
// before it gets here, so the relay only ever handles ciphertext.
//
// It runs inside this same program, so there is nothing extra to deploy.

// ICEServer is the shape WebRTC expects in `new RTCPeerConnection({ iceServers })`.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

type Relay struct {
	server *turn.Server
	cfg    Config
}

// StartRelay opens the UDP port and begins relaying. The caller must have
// checked that cfg.TurnPublicIP is set.
func StartRelay(cfg Config) (*Relay, error) {
	conn, err := net.ListenPacket("udp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(cfg.TurnPort)))
	if err != nil {
		return nil, fmt.Errorf("open TURN port %d/udp: %w", cfg.TurnPort, err)
	}

	loggers := logging.NewDefaultLoggerFactory()

	server, err := turn.NewServer(turn.ServerConfig{
		Realm:         cfg.TurnRealm,
		LoggerFactory: loggers,
		// Passwords are short-lived and signed with TURN_SECRET. The relay can
		// check one without storing anything: it re-computes the signature.
		AuthHandler: turn.LongTermTURNRESTAuthHandler(cfg.TurnSecret, loggers.NewLogger("turn")),
		PacketConnConfigs: []turn.PacketConnConfig{{
			PacketConn: conn,
			RelayAddressGenerator: &turn.RelayAddressGeneratorPortRange{
				RelayAddress: net.ParseIP(cfg.TurnPublicIP), // the address handed to clients
				Address:      "0.0.0.0",                     // the address actually listened on
				MinPort:      uint16(cfg.TurnMinPort),
				MaxPort:      uint16(cfg.TurnMaxPort),
			},
			PermissionHandler: peerFilter(cfg.TurnAllowPrivatePeers),
		}},
	})
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("start TURN relay: %w", err)
	}
	return &Relay{server: server, cfg: cfg}, nil
}

// peerFilter decides which addresses the relay may forward traffic to.
//
// Without this, a TURN relay is a way into the server's own private network:
// a client could ask it to send packets to 127.0.0.1 or 10.0.0.5 and reach
// things that are not exposed to the internet. So private, loopback and
// link-local addresses are refused unless explicitly allowed for testing.
func peerFilter(allowPrivate bool) turn.PermissionHandler {
	return func(_ net.Addr, peerIP net.IP) bool {
		if allowPrivate {
			return true
		}
		return !(peerIP.IsLoopback() || peerIP.IsPrivate() || peerIP.IsLinkLocalUnicast() ||
			peerIP.IsLinkLocalMulticast() || peerIP.IsMulticast() || peerIP.IsUnspecified())
	}
}

// ICEServers returns the STUN and TURN entries for one client, including a
// temporary password that stops working after cfg.TurnCredentialTTL.
func (r *Relay) ICEServers(clientID string) ([]ICEServer, error) {
	username, password, err := turn.GenerateLongTermTURNRESTCredentials(r.cfg.TurnSecret, clientID, r.cfg.TurnCredentialTTL)
	if err != nil {
		return nil, err
	}
	address := net.JoinHostPort(r.cfg.TurnHost, strconv.Itoa(r.cfg.TurnPort))
	return []ICEServer{
		// The same port also answers STUN ("what is my public address?").
		{URLs: []string{"stun:" + address}},
		{URLs: []string{"turn:" + address + "?transport=udp"}, Username: username, Credential: password},
	}, nil
}

func (r *Relay) Close() error {
	return r.server.Close()
}

// ============================================================================
// TOOLS: key setup and a command-line prover
// ============================================================================

// runZKSetup creates the two key files for the location circuit.
//
//	go run . zksetup
//
// It writes:
//
//	zk/geofence.vk   verifying key. PUBLIC. The server needs it to check proofs.
//	zk/geofence.pk   proving key.   PUBLIC. Phones need it to make proofs.
//
// Run this once. If you run it again, every old proof and every app holding
// the old proving key stops working, so both sides must switch to the new files.
//
// About trust: Groth16 setup briefly creates secret random numbers ("toxic
// waste"). Anyone who kept them could forge proofs. This tool discards them
// when it exits, so the keys are as trustworthy as the machine and person
// that ran it. That is fine for a project. A public service would run a
// multi-party ceremony so that no single person ever holds the secret.
func runZKSetup(args []string) {
	flags := flag.NewFlagSet("zksetup", flag.ExitOnError)
	dir := flags.String("out", "zk", "folder to write the key files into")
	force := flags.Bool("force", false, "replace existing keys (breaks every existing proof and app)")
	flags.Parse(args)

	vkPath := filepath.Join(*dir, "geofence.vk")
	pkPath := filepath.Join(*dir, "geofence.pk")

	if _, err := os.Stat(vkPath); err == nil && !*force {
		log.Fatalf("%s already exists. Making new keys would break existing proofs. Use -force if you mean it.", vkPath)
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		log.Fatal(err)
	}

	ccs, err := CompileCircuit()
	if err != nil {
		log.Fatalf("compile circuit: %v", err)
	}
	pk, vk, err := groth16.Setup(ccs)
	if err != nil {
		log.Fatalf("setup: %v", err)
	}

	writeKey := func(path string, key io.WriterTo) int64 {
		file, err := os.Create(path)
		if err != nil {
			log.Fatalf("write %s: %v", path, err)
		}
		defer file.Close()
		size, err := key.WriteTo(file)
		if err != nil {
			log.Fatalf("write %s: %v", path, err)
		}
		return size
	}
	vkSize := writeKey(vkPath, vk)
	pkSize := writeKey(pkPath, pk)

	fmt.Printf("Circuit: %d constraints\n", ccs.GetNbConstraints())
	fmt.Printf("Wrote %s (%d bytes)  for the server\n", vkPath, vkSize)
	fmt.Printf("Wrote %s (%d bytes)  for provers (phones)\n", pkPath, pkSize)
}

// runZKProve makes a real location proof from the command line.
//
// It does what the phone will do: take a private location, the public area
// and the server's nonce, and produce a proof. Use it to test the server
// before the phone can make proofs itself, and as the reference for how the
// phone's prover must behave.
//
//	go run . zkprove -lat 17.385044 -lon 78.486001 -area 17384300,17385700,78485200,78486800 -nonce 123456789
//
// The area is minLat,maxLat,minLon,maxLon in microdegrees (degrees x 1,000,000),
// exactly as the server sends it in the "challenge" message. The output is the
// base64 text to send back as {"type":"proof","payload":{"proof":"..."}}.
func runZKProve(args []string) {
	flags := flag.NewFlagSet("zkprove", flag.ExitOnError)
	lat := flags.Float64("lat", 0, "your latitude in degrees (private: it is not in the output)")
	lon := flags.Float64("lon", 0, "your longitude in degrees (private: it is not in the output)")
	areaText := flags.String("area", "", "minLat,maxLat,minLon,maxLon in microdegrees")
	nonceText := flags.String("nonce", "", "the nonce from the server's challenge")
	pkPath := flags.String("pk", "zk/geofence.pk", "proving key file")
	flags.Parse(args)

	fields := strings.Split(*areaText, ",")
	if len(fields) != 4 {
		log.Fatal("-area needs 4 numbers: minLat,maxLat,minLon,maxLon")
	}
	var bounds [4]int64
	for i, field := range fields {
		value, err := strconv.ParseInt(strings.TrimSpace(field), 10, 64)
		if err != nil {
			log.Fatalf("-area: %q is not a whole number", field)
		}
		bounds[i] = value
	}
	area := Area{MinLat: bounds[0], MaxLat: bounds[1], MinLon: bounds[2], MaxLon: bounds[3]}
	if err := area.Validate(); err != nil {
		log.Fatalf("-area: %v", err)
	}
	nonce, ok := new(big.Int).SetString(*nonceText, 10)
	if !ok {
		log.Fatal("-nonce must be the number from the challenge")
	}

	file, err := os.Open(*pkPath)
	if err != nil {
		log.Fatalf("open proving key (run `go run . zksetup` first): %v", err)
	}
	defer file.Close()
	pk := groth16.NewProvingKey(proofCurve)
	if _, err := pk.ReadFrom(file); err != nil {
		log.Fatalf("read proving key: %v", err)
	}

	ccs, err := CompileCircuit()
	if err != nil {
		log.Fatalf("compile circuit: %v", err)
	}
	proof, err := ProveLocation(ccs, pk, *lat, *lon, area, nonce)
	if err != nil {
		if !area.Contains(*lat, *lon) {
			log.Fatal("that location is outside the area, so no valid proof exists")
		}
		log.Fatalf("prove: %v", err)
	}
	fmt.Println(base64.StdEncoding.EncodeToString(proof))
}
