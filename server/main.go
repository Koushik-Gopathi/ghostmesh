// GhostMesh backend.
//
// One program that does three jobs:
//
//	signaling   introduces the laptop and the phone
//	location    checks zero-knowledge location proofs
//	protection  rate limits and connection caps
//
// Everything is kept in memory. Nothing about rooms, devices or files is
// written to disk. Search for "====" to jump between sections.
//
// It listens for plain http:// and ws://. The host in front of it (Render, or
// any reverse proxy) provides https:// and wss://.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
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
	"golang.org/x/time/rate"
)

// ============================================================================
// STARTING UP
// ============================================================================

func main() {
	logger.Disable() // silence the ZK library's own debug output

	cfg, err := LoadConfig()
	if err != nil {
		log.Fatalf("[CONFIG] %v", err)
	}
	app, err := NewApp(cfg)
	if err != nil {
		log.Fatalf("[START] %v", err)
	}

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[FATAL] %v", err)
		}
	}()

	log.Printf("GhostMesh backend ready on port %s (clients use /ws)", cfg.Port)
	switch {
	case cfg.ZKMode == zkModeEnforce:
		log.Println("  Location proof: ENFORCED. Every join needs a valid Groth16 proof.")
	case app.verifier != nil:
		log.Println("  Location proof: DEV MODE. The old placeholder is accepted. NOT secure: set ZK_MODE=enforce for real use.")
	default:
		log.Println("  Location proof: DEV MODE, no verifying key found. Only the placeholder check runs. NOT secure.")
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("[SYSTEM] Shutting down...")

	// Close the WebSockets first: http.Server.Shutdown does not do that itself.
	app.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	server.Shutdown(ctx)
}

// ============================================================================
// CONFIGURATION
// ============================================================================

// Config is every setting the server reads, all from environment variables.
type Config struct {
	Port           string   // PORT: where to listen. Default 8080. Render sets this itself
	AllowedOrigins []string // ALLOWED_ORIGINS: websites allowed to connect. Empty = any
	TrustProxy     bool     // TRUST_PROXY: read the visitor's IP from X-Forwarded-For
	ZKMode         string   // ZK_MODE: "dev" or "enforce"
	ZKVerifyingKey string   // ZK_VKEY_PATH: the circuit's verifying key file
	// TURN_URLS, TURN_USERNAME, TURN_CREDENTIAL: a relay (TURN) service for
	// devices whose networks block a direct link. Sent to both devices when
	// they enter a room. Empty = no relay.
	IceServers []ICEServer
	Limits     Limits
}

// ICEServer is one STUN or TURN server, in the shape WebRTC expects in
// new RTCPeerConnection({ iceServers }).
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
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

// LoadConfig reads the environment and refuses to start on a bad setting.
func LoadConfig() (Config, error) {
	cfg := Config{
		Port:           envString("PORT", "8080"),
		TrustProxy:     strings.EqualFold(envString("TRUST_PROXY", "false"), "true"),
		ZKMode:         strings.ToLower(envString("ZK_MODE", zkModeDev)),
		ZKVerifyingKey: envString("ZK_VKEY_PATH", "zk/geofence.vk"),
		Limits: Limits{
			MaxRooms:          10000,
			MaxConnsPerIP:     20,
			ConnsPerMinute:    60,
			CreatesPerMinute:  20,
			JoinsPerMinute:    30,
			MessagesPerSecond: 50,
		},
	}
	for _, origin := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, origin)
		}
	}
	if cfg.ZKMode != zkModeDev && cfg.ZKMode != zkModeEnforce {
		return Config{}, fmt.Errorf("ZK_MODE must be %q or %q, got %q", zkModeDev, zkModeEnforce, cfg.ZKMode)
	}
	var turnURLs []string
	for _, u := range strings.Split(os.Getenv("TURN_URLS"), ",") {
		if u = strings.TrimSpace(u); u != "" {
			turnURLs = append(turnURLs, u)
		}
	}
	if len(turnURLs) > 0 {
		relay := ICEServer{URLs: turnURLs, Username: envString("TURN_USERNAME", ""), Credential: envString("TURN_CREDENTIAL", "")}
		if relay.Username == "" || relay.Credential == "" {
			return Config{}, errors.New("TURN_URLS needs TURN_USERNAME and TURN_CREDENTIAL too")
		}
		cfg.IceServers = []ICEServer{relay}
	}
	return cfg, nil
}

// ============================================================================
// THE APP: wiring, HTTP routes, origin check
// ============================================================================

// App is the whole server. Building it separately from main() lets the tests
// start a real one.
type App struct {
	cfg      Config
	hub      *RoomHub
	verifier *Verifier // nil when no verifying key is available (dev mode only)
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
		hub:        NewRoomHub(cfg.Limits.MaxRooms, cfg.IceServers),
		connRate:   newPerMinuteLimiter(cfg.Limits.ConnsPerMinute),
		createRate: newPerMinuteLimiter(cfg.Limits.CreatesPerMinute),
		joinRate:   newPerMinuteLimiter(cfg.Limits.JoinsPerMinute),
		conns:      &connCounter{counts: make(map[string]int), max: cfg.Limits.MaxConnsPerIP},
	}
	app.upgrader = websocket.Upgrader{ReadBufferSize: 32 * 1024, WriteBufferSize: 32 * 1024, CheckOrigin: app.checkOrigin}

	// The verifying key is required when enforcing, optional in dev.
	verifier, err := LoadVerifier(cfg.ZKVerifyingKey)
	switch {
	case err == nil:
		app.verifier = verifier
	case cfg.ZKMode == zkModeEnforce:
		return nil, fmt.Errorf("ZK_MODE=enforce needs the verifying key at %s: %w", cfg.ZKVerifyingKey, err)
	case !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("load verifying key: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	app.stopBackground = cancel
	go app.cleanup(ctx)
	return app, nil
}

// cleanup removes expired rooms every minute, and forgets idle IP addresses
// so the limit tables cannot grow forever.
func (a *App) cleanup(ctx context.Context) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			a.hub.removeExpiredRooms(now)
			for _, limiter := range []*keyedLimiter{a.connRate, a.createRate, a.joinRate} {
				limiter.forget(10 * time.Minute)
			}
		}
	}
}

// checkOrigin decides which websites may open a WebSocket to this server.
// With ALLOWED_ORIGINS unset, any website may. Phone apps send no Origin
// header and are always allowed: this check only guards against other websites.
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

// Handler returns the HTTP routes: /ws for clients, /healthz for monitoring.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", a.serveWS)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		rooms, clients := a.hub.Counts()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status": "ok", "mode": "stateless_ram", "active_rooms": rooms, "connections": clients, "zk_mode": a.cfg.ZKMode,
		})
	})
	return mux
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
		// Twice the per-second rate may arrive at once: WebRTC sends its ICE
		// candidates in a burst.
		limiter: rate.NewLimiter(rate.Limit(perSecond), perSecond*2),
	}
	a.hub.register(client)
	go client.writePump()
	go client.readPump()
}

// Close stops background work and drops every connection.
func (a *App) Close() {
	a.stopBackground()
	a.hub.closeAll()
}

// ============================================================================
// ROOMS: who is in which room, and passing messages between them
// ============================================================================

const (
	roomTTL         = 10 * time.Minute // a room waiting for a second device lives this long
	cleanupInterval = 1 * time.Minute
)

// Room IDs come from clients, so only accept a safe, predictable shape.
// The mobile app's QR scanner uses the same rule.
var roomIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)

// Error codes sent in every "error" message, next to the human message.
// Clients decide what to show from the code, so rewording a message never
// breaks them. Keep this list in sync with PROTOCOL.md.
const (
	codeRoomNotFound     = "room_not_found"
	codeRoomFull         = "room_full"
	codeRoomExists       = "room_exists"
	codeAlreadyInRoom    = "already_in_room"
	codeInvalidRoomID    = "invalid_room_id"
	codeServerFull       = "server_full"
	codeRateLimited      = "rate_limited"
	codeInvalidArea      = "invalid_area"
	codeAreaRequired     = "area_required"
	codeProofRequired    = "proof_required"
	codeProofInvalid     = "proof_invalid"
	codeOutsideArea      = "outside_area"
	codeProofUnavailable = "proof_unavailable"
	codeNoChallenge      = "no_challenge"
	codeChallengeExpired = "challenge_expired"
)

// clientError is an error a client can cause: a code for programs and a plain
// message for people.
type clientError struct{ code, message string }

func (e clientError) Error() string { return e.message }

// Errors a client can cause. The text is shown to the user, so keep it plain.
var (
	errRoomNotFound = clientError{codeRoomNotFound, "room does not exist or expired"}
	errRoomFull     = clientError{codeRoomFull, "room is full (max 2 peers)"}
	errRoomExists   = clientError{codeRoomExists, "room already exists"}
	errAlreadyIn    = clientError{codeAlreadyInRoom, "this connection is already in a room"}
	errBadRoomID    = clientError{codeInvalidRoomID, "invalid room id: use 4 to 64 letters, digits, '-' or '_'"}
	errServerFull   = clientError{codeServerFull, "the server is at capacity, try again shortly"}
)

// Envelope is the one JSON shape every message uses, in both directions.
type Envelope struct {
	Type     string          `json:"type"`
	RoomID   string          `json:"roomId"`
	SenderID string          `json:"senderId"`
	Payload  json.RawMessage `json:"payload,omitempty"`
}

// readyPayload is sent with room_created and room_joined: the room is ready,
// and here is the relay to use if the direct link fails.
func readyPayload(iceServers []ICEServer) map[string]any {
	payload := map[string]any{"status": "ready"}
	if len(iceServers) > 0 {
		payload["iceServers"] = iceServers
	}
	return payload
}

// envelope builds a server-to-client message.
func envelope(msgType, roomID string, payload any) []byte {
	env := Envelope{Type: msgType, RoomID: roomID, SenderID: "server"}
	if payload != nil {
		env.Payload, _ = json.Marshal(payload)
	}
	out, _ := json.Marshal(env)
	return out
}

// RoomSession is one room: the laptop that made it, and the phone that joined.
type RoomSession struct {
	Host *Client
	Peer *Client
	Area *Area // where a joining device must prove it is. nil = no location gate
	// WaitingSince is when the room last became empty of a peer: at creation,
	// and again each time a peer leaves. Expiry counts from here.
	WaitingSince time.Time
}

// RoomHub holds every room and every connection, in memory only.
type RoomHub struct {
	sync.RWMutex
	Rooms    map[string]*RoomSession
	clients  map[*Client]struct{}
	maxRooms int
	// iceServers is the relay sent to a device when it is admitted to a room.
	iceServers []ICEServer
}

func NewRoomHub(maxRooms int, iceServers []ICEServer) *RoomHub {
	return &RoomHub{Rooms: make(map[string]*RoomSession), clients: make(map[*Client]struct{}), maxRooms: maxRooms, iceServers: iceServers}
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

	switch {
	case host.RoomID != "":
		return errAlreadyIn
	case h.Rooms[roomID] != nil:
		return errRoomExists
	case len(h.Rooms) >= h.maxRooms:
		return errServerFull
	}
	h.Rooms[roomID] = &RoomSession{Host: host, Area: area, WaitingSince: time.Now()}
	host.RoomID = roomID
	log.Printf("[HUB] Room %s created by %s (location gate: %t)", roomID, host.ID, area != nil)
	return nil
}

// RoomArea reports whether a room exists and what area it requires.
func (h *RoomHub) RoomArea(roomID string) (area *Area, exists bool) {
	h.RLock()
	defer h.RUnlock()
	session, exists := h.Rooms[roomID]
	if !exists {
		return nil, false
	}
	return session.Area, true
}

// AdmitPeer puts a device into a room. Call it only AFTER any location proof
// has been verified.
func (h *RoomHub) AdmitPeer(roomID string, peer *Client) error {
	h.Lock()
	defer h.Unlock()

	// The room may have changed while the proof was being checked.
	session, exists := h.Rooms[roomID]
	switch {
	case !exists:
		return errRoomNotFound
	case peer.RoomID != "":
		return errAlreadyIn
	case session.Peer != nil:
		return errRoomFull
	}
	session.Peer = peer
	peer.RoomID = roomID
	log.Printf("[HUB] Peer %s admitted into room %s", peer.ID, roomID)

	// Tell both sides. The joiner needs a clear "you are in".
	peer.Send(envelope("room_joined", roomID, readyPayload(h.iceServers)))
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

	session := h.Rooms[sender.RoomID]
	if session == nil {
		return
	}
	switch {
	case sender == session.Host && session.Peer != nil:
		session.Peer.Send(raw)
	case sender == session.Peer:
		session.Host.Send(raw)
	}
}

// RemoveClient is called when a connection ends.
func (h *RoomHub) RemoveClient(client *Client) {
	h.Lock()
	defer h.Unlock()

	delete(h.clients, client)
	roomID := client.RoomID
	client.RoomID = ""
	session := h.Rooms[roomID]
	if session == nil {
		return
	}

	left := func(to *Client, message string, roomClosed bool) {
		to.Send(envelope("peer_left", roomID, map[string]any{"message": message, "roomClosed": roomClosed}))
	}
	switch client {
	case session.Host:
		// The host owns the room. When the host leaves, the room is gone.
		if session.Peer != nil {
			session.Peer.RoomID = ""
			left(session.Peer, "The other device disconnected. The room is closed.", true)
		}
		delete(h.Rooms, roomID)
		log.Printf("[HUB] Room %s removed: host left", roomID)
	case session.Peer:
		// The room stays open so another device can join.
		session.Peer = nil
		session.WaitingSince = time.Now()
		left(session.Host, "The other device disconnected.", false)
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
		session.Host.RoomID = ""
		session.Host.Send(envelope("room_expired", roomID, map[string]string{"message": "Nobody joined in time. Create a new room."}))
		delete(h.Rooms, roomID)
		log.Printf("[HUB] Room %s expired", roomID)
	}
}

// closeAll ends every connection. Used on shutdown.
func (h *RoomHub) closeAll() {
	h.RLock()
	defer h.RUnlock()
	for c := range h.clients {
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
	rand.Read(b)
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

func (c *Client) sendError(roomID, code, msg string) {
	c.Send(envelope("error", roomID, map[string]string{"code": code, "message": msg}))
}

// sendClientError sends an error returned by the room hub, keeping its code.
func (c *Client) sendClientError(roomID string, err error) {
	var ce clientError
	if errors.As(err, &ce) {
		c.sendError(roomID, ce.code, ce.message)
		return
	}
	c.sendError(roomID, codeServerFull, err.Error())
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
		return c.Conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		_, message, err := c.Conn.ReadMessage()
		if err != nil {
			return
		}

		// The per-connection message limit.
		if !c.limiter.Allow() {
			c.violations++
			if c.violations == 1 || c.violations%50 == 0 {
				c.sendError("", codeRateLimited, "too many messages, slow down")
			}
			if c.violations > maxRateViolations {
				log.Printf("[LIMIT] Closing %s (%s): message flood", c.ID, c.IP)
				return
			}
			continue
		}

		var env Envelope
		if err := json.Unmarshal(message, &env); err != nil {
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
		}
	}
}

func (c *Client) handleCreate(env Envelope) {
	if !c.app.createRate.Allow(c.IP) {
		c.sendError(env.RoomID, codeRateLimited, "too many rooms created, wait a minute")
		return
	}

	var request struct {
		Area *Area `json:"area"`
	}
	json.Unmarshal(env.Payload, &request) // no payload, or no area, is fine
	if request.Area != nil {
		if err := request.Area.Validate(); err != nil {
			c.sendError(env.RoomID, codeInvalidArea, "invalid area: "+err.Error())
			return
		}
	}
	if c.app.cfg.ZKMode == zkModeEnforce && request.Area == nil {
		c.sendError(env.RoomID, codeAreaRequired, "this server requires an area: send payload.area with minLat, maxLat, minLon, maxLon")
		return
	}

	if err := c.app.hub.CreateRoom(env.RoomID, c, request.Area); err != nil {
		c.sendClientError(env.RoomID, err)
		return
	}
	c.Send(envelope("room_created", env.RoomID, readyPayload(c.app.cfg.IceServers)))
}

// handleJoin starts a join. Depending on the room and the server's mode it
// either admits the device, or answers with a location challenge.
func (c *Client) handleJoin(env Envelope) {
	// Limiting attempts per IP is what stops someone guessing room IDs.
	if !c.app.joinRate.Allow(c.IP) {
		c.sendError(env.RoomID, codeRateLimited, "too many join attempts, wait a minute")
		return
	}
	area, exists := c.app.hub.RoomArea(env.RoomID)
	if !exists {
		c.sendClientError(env.RoomID, errRoomNotFound)
		return
	}

	// Old placeholder proof: accepted in dev mode only.
	if hasLegacy, legacyErr := checkLegacyProof(env.Payload); hasLegacy {
		switch {
		case c.app.cfg.ZKMode == zkModeEnforce:
			c.sendError(env.RoomID, codeProofRequired, "this server requires a real location proof: send join_room without a payload and answer the challenge")
		case legacyErr != nil:
			c.sendError(env.RoomID, codeOutsideArea, "zk-snark verification failed: "+legacyErr.Error())
		default:
			c.admit(env.RoomID)
		}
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
		c.sendError(env.RoomID, codeProofUnavailable, "real location proofs are not set up on this server (missing verifying key)")
		return
	}
	nonce := NewNonce()
	c.pending = &challenge{roomID: env.RoomID, nonce: nonce, area: *area, expires: time.Now().Add(challengeTTL)}
	c.Send(envelope("challenge", env.RoomID, map[string]any{
		"nonce": nonce.String(), "area": area, "expiresIn": int(challengeTTL.Seconds()),
	}))
}

// handleProof checks the answer to a challenge with real Groth16 verification.
func (c *Client) handleProof(env Envelope) {
	// A challenge works once. Clear it before checking, so a failed or slow
	// attempt can never be retried against the same nonce.
	pending := c.pending
	c.pending = nil

	if pending == nil {
		c.sendError(env.RoomID, codeNoChallenge, "no challenge is waiting: send join_room first")
		return
	}
	if time.Now().After(pending.expires) {
		c.sendError(pending.roomID, codeChallengeExpired, "the challenge expired, send join_room again")
		return
	}

	var answer struct {
		Proof string `json:"proof"`
	}
	json.Unmarshal(env.Payload, &answer)

	// The area and nonce come from the server's memory, never from the phone.
	// This runs without the hub's lock, so a slow check cannot stall other rooms.
	if err := c.app.verifier.Verify(answer.Proof, pending.area, pending.nonce); err != nil {
		log.Printf("[ZK] Proof from %s for room %s rejected: %v", c.ID, pending.roomID, err)
		c.sendError(pending.roomID, codeProofInvalid, "zk-snark verification failed: "+err.Error())
		return
	}
	log.Printf("[ZK] Groth16 proof from %s verified for room %s", c.ID, pending.roomID)
	c.admit(pending.roomID)
}

func (c *Client) admit(roomID string) {
	if err := c.app.hub.AdmitPeer(roomID, c); err != nil {
		c.sendClientError(roomID, err)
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
	return &keyedLimiter{
		entries: make(map[string]*limiterEntry),
		limit:   rate.Limit(float64(perMinute) / 60.0),
		burst:   max(3, perMinute/4),
	}
}

// Allow reports whether the key may act now, and uses up one token if so.
func (k *keyedLimiter) Allow(key string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	entry := k.entries[key]
	if entry == nil {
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
	if c.counts[ip]--; c.counts[ip] <= 0 {
		delete(c.counts, ip)
	}
}

// clientIP finds who is really connecting.
//
// Behind a proxy (Render, Caddy, nginx) every request appears to come from the
// proxy, and the real address is in X-Forwarded-For. That header is easy to
// fake, so only trust it when the server is told to.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		first := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0])
		if net.ParseIP(first) != nil {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ============================================================================
// LOCATION PROOF
// ============================================================================
//
// The circuit proves one statement:
//
//	"I know a latitude and longitude that lie inside this box,
//	 and I made this proof for this exact challenge (nonce)."
//
// The latitude and longitude are PRIVATE: they never leave the phone.
// The box and the nonce are PUBLIC: the server already knows them.

const (
	challengeTTL  = 60 * time.Second // how long a phone has to answer a challenge
	maxProofBytes = 4096

	// Circuits only understand whole, non-negative numbers. So a coordinate in
	// degrees becomes "microdegrees, shifted to be positive":
	//
	//	latitude  17.385044  ->  (17.385044 + 90)  * 1,000,000 = 107385044
	//	longitude 78.486671  ->  (78.486671 + 180) * 1,000,000 = 258486671
	latShift = 90 * 1_000_000
	lonShift = 180 * 1_000_000
)

// proofCurve is the elliptic curve every proof uses.
const proofCurve = ecc.BN254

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
	api.AssertIsEqual(api.Mul(c.Nonce, c.Lat), api.Mul(c.Lat, c.Nonce))
	return nil
}

// CompileCircuit turns the circuit into the constraint system a prover needs.
// The server itself never calls this: checking a proof needs only the key.
func CompileCircuit() (constraint.ConstraintSystem, error) {
	return frontend.Compile(proofCurve.ScalarField(), r1cs.NewBuilder, &GeofenceCircuit{})
}

// publicInputs is the part of the circuit the server fills in.
func publicInputs(area Area, nonce *big.Int) GeofenceCircuit {
	return GeofenceCircuit{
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
	rand.Read(buf)
	return new(big.Int).SetBytes(buf)
}

// Verifier checks location proofs. It holds only the verifying key, which is
// public. It can check proofs but could never make one.
type Verifier struct {
	vk groth16.VerifyingKey
}

// LoadVerifier reads the verifying key file (zk/geofence.vk).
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
	raw, err := base64.StdEncoding.DecodeString(proofBase64)
	if err != nil {
		return errors.New("proof is not valid base64")
	}
	proof := groth16.NewProof(proofCurve)
	if _, err := proof.ReadFrom(bytes.NewReader(raw)); err != nil {
		return errors.New("proof is not in the expected format")
	}

	inputs := publicInputs(area, nonce)
	publicWitness, err := frontend.NewWitness(&inputs, proofCurve.ScalarField(), frontend.PublicOnly())
	if err != nil {
		return fmt.Errorf("build public witness: %w", err)
	}
	if err := groth16.Verify(proof, v.vk, publicWitness); err != nil {
		return errors.New("proof is not valid for this area and challenge")
	}
	return nil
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

// checkLegacyProof is NOT verification. It only reads whether the client
// claims to be inside. It exists so development can continue before phones
// can make real proofs, and it is refused outright when ZK_MODE=enforce.
func checkLegacyProof(raw json.RawMessage) (present bool, err error) {
	var proof struct {
		PublicSignals []string `json:"publicSignals"`
	}
	if json.Unmarshal(raw, &proof) != nil || proof.PublicSignals == nil {
		return false, nil
	}
	if len(proof.PublicSignals) == 0 || proof.PublicSignals[0] != "1" {
		return true, errors.New("coordinates fall outside designated geofence boundary")
	}
	return true, nil
}
