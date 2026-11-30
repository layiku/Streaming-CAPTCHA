# LSDC Interface Design Document

> **Language:** **English** | [简体中文](zh-CN/interfaces.md)

This document is the authoritative contract for all public interfaces.
All implementation must satisfy these definitions.

---

## 1. Go Interfaces — Package by Package

### `internal/color`

```go
// DeltaL returns the CIELAB L* difference between two sRGB colors.
// Both inputs are 8-bit (0-255) per channel.
func DeltaL(r1, g1, b1, r2, g2, b2 uint8) float64

// ToLAB converts an sRGB color to CIELAB (L*, a*, b*).
func ToLAB(r, g, b uint8) (l, a, bStar float64)

// PulseColor returns the sRGB color for a Perlin noise pulse value in [0,1].
// Uses a CIELAB-linear ramp so DeltaL* is perceptually uniform.
func PulseColor(pulse float64) (r, g, b uint8)
```

---

### `internal/config`

```go
type Config struct {
    // Network
    Addr string // LSDC_ADDR, default "0.0.0.0:8099"

    // Storage
    PoolPath   string // LSDC_POOL_PATH, required
    DataPath   string // LSDC_DATA_PATH; defaults to PoolPath when unset
    ConfigFile string // LSDC_CONFIG, optional yaml path

    // Mode
    Dev bool // LSDC_DEV, localhost-only ICE

    // Auth
    ConsoleSecret   []byte // LSDC_CONSOLE_SECRET, min 32 bytes, required
    AdminBcryptCost int    // LSDC_ADMIN_BCRYPT_COST, default 12, min 12
    AdminSeedUser   string // LSDC_ADMIN_SEED_USER, optional
    AdminSeedPass   string // LSDC_ADMIN_SEED_PASS, optional

    // Behavioral scorer signal weights (lsdc.yaml / hot-reloadable)
    BehavioralWeightCurvature float64 // behavioral_weight_curvature, default 0.25
    BehavioralWeightFitts     float64 // behavioral_weight_fitts,     default 0.35
    BehavioralWeightAccel     float64 // behavioral_weight_accel,     default 0.25
    BehavioralWeightPause     float64 // behavioral_weight_pause,     default 0.15

    // Tuning (lsdc.yaml / hot-reloadable)
    MaxSessions       int           // max_sessions, default 10000
    SessionTTL        time.Duration // session_ttl, default 30s
    ICETimeoutSec     int           // ice_timeout_sec, default 5
    DCOpenTimeoutSec  int           // dc_open_timeout_sec, default 3
    ForceDrainSec     int           // force_drain_sec, default 35
    PoolSwapIntervalM int           // pool_swap_interval_min, default 10
    NoiseOctaves      int           // noise_octaves, default 4, range 1-8
    NoisePersistence  float64       // noise_persistence, default 0.5
    ToleranceFrames   int           // tolerance_frames, default 2, range 1-5
    BehaviorThreshold float64       // behavior_threshold, default 0.70
    RateLimitPerMin   int           // rate_limit_per_min, default 10
    DCMsgRateLimit    int           // dc_msg_rate_limit, default 10
}

// Load reads env vars and optional YAML config file.
// Returns error if ConsoleSecret is absent or < 32 bytes.
func Load() (*Config, error)

// HotReload merges updatable fields from a partial config map.
// Non-updatable fields (Addr, PoolPath, ConsoleSecret) are ignored.
func (c *Config) HotReload(fields map[string]any) error

// Snapshot returns a copy of the current config (safe for JSON serialisation).
func (c *Config) Snapshot() Config
```

---

### `internal/encoder`

```go
// Encoder encodes YCbCr pixel buffers to H.264 Annex-B NAL units.
type Encoder interface {
    // Encode encodes one frame. Returns Annex-B bytes or error.
    Encode(frame *image.YCbCr) ([]byte, error)
    // Close releases encoder resources.
    Close() error
}

// NewEncoder returns an H.264 encoder configured for 320x240 @ 10FPS,
// Baseline 3.0, CBR. CGO_ENABLED=0 — uses a pure-Go H.264 library.
func NewEncoder(cfg *config.Config) (Encoder, error)
```

---

### `internal/pool`

```go
// IndexRecord is the 24-byte binary record in every .idx file.
// Layout (little-endian):
//   [0:8]   ByteOffset     uint64  — file offset of NALU in .h264 file
//   [8:12]  NaluLength     uint32  — byte length of NALU
//   [12:16] LuminanceDelta float32 — CIELAB DeltaL* of pulse frame
//   [16:20] CRC32          uint32  — CRC32 of NALU bytes
//   [20:24] Reserved       uint32  — zero (future use)
type IndexRecord struct {
    ByteOffset     uint64
    NaluLength     uint32
    LuminanceDelta float32
    CRC32          uint32
    Reserved       uint32
}

// NaluPool provides zero-copy random access to NAL units from a mmap'd pool.
type NaluPool interface {
    // Read returns a sub-slice of the mmap region for the given frame index.
    // The slice is valid only until the next RLock/RUnlock cycle.
    // Returns ErrCRCMismatch if stored CRC32 does not match computed value.
    Read(frameIndex uint32) ([]byte, error)
    // FrameCount returns the total number of frames in this pool.
    FrameCount() uint32
    // Close unmaps the memory region and releases file handles.
    Close() error
}

// HotColdPool manages two NaluPool instances and provides atomic swap.
type HotColdPool interface {
    // Acquire returns the current hot NaluPool under RLock.
    // Caller MUST call Release after the NALU slice is consumed.
    Acquire() (NaluPool, func())
    // CurrentEpoch returns the current pool epoch (uint64).
    CurrentEpoch() uint64
    // RequestSwap enqueues a swap to newPoolPath.
    // Returns immediately; swap executes asynchronously in swapper goroutine.
    RequestSwap(newPoolPath string) error
    // Close shuts down the swapper goroutine and releases all resources.
    Close() error
}

// Load opens and mmaps all .h264/.idx pairs in dir, validates CRC32 on idx.
func Load(dir string) (*NaluPool, error)

// NewHotColdPool initialises with an already-loaded hot pool.
func NewHotColdPool(hot *NaluPool) *HotColdPool

var ErrCRCMismatch = errors.New("pool: CRC32 mismatch")
var ErrFrameOutOfRange = errors.New("pool: frame index out of range")
```

---

### `internal/renderer`

```go
// FrameParams controls rendering of a single frame.
type FrameParams struct {
    Seed        uint64
    FrameIndex  uint32
    Octaves     int
    Persistence float64
}

// Renderer generates YCbCr pixel buffers from Perlin noise.
type Renderer interface {
    // Render generates a 320x240 YCbCr frame.
    Render(p FrameParams) (*image.YCbCr, error)
}

// NewRenderer returns a Renderer using 3D Perlin noise (never sin(t)).
func NewRenderer() Renderer
```

---

### `internal/session`

```go
// Session holds the state for one active CAPTCHA challenge.
type Session struct {
    ID         string        // UUID v4
    PoolEpoch  uint64        // epoch at creation — immutable after set
    Nonce      string        // 32-byte hex, single-use
    ClientIP   string
    UserAgent  string
    CreatedAt  time.Time
    ExpiresAt  time.Time
    State      SessionState  // active | completed | terminated
}

type SessionState string
const (
    SessionActive     SessionState = "active"
    SessionCompleted  SessionState = "completed"
    SessionTerminated SessionState = "terminated"
)

// SessionStore manages CAPTCHA session lifecycle.
type SessionStore interface {
    Create(clientIP, userAgent string, poolEpoch uint64) (*Session, context.Context, error)
    Get(id string) (*Session, error)
    List() []*Session
    ForceTerminate(id string) error
    Close() error
}

// NonceStore issues and consumes single-use nonces.
type NonceStore interface {
    Reserve(sessionID string) (nonce string, err error)
    Consume(nonce string) error
}

var ErrSessionNotFound  = errors.New("session: not found")
var ErrSessionExpired   = errors.New("session: expired")
var ErrNonceReplayed    = errors.New("session: nonce already consumed")
```

---

### `internal/validate`

```go
// ValidateRequest carries all inputs to the 7-stage pipeline.
// Defined here so validator never needs to import internal/session.
type ValidateRequest struct {
    SessionID        string
    PoolEpoch        uint64    // from session at creation time
    Nonce            string
    ReportedFrame    uint32    // client-reported frame index
    ClickX           float32   // normalised [0,1]
    ClickY           float32   // normalised [0,1]
    TimingSamples    []int64   // client-side timestamps (ms)
    RTT              int64     // RTCP-measured round-trip time (ms)
    BehavioralSamples []BehavioralSample
}

// BehavioralSample is one mouse/pointer event from the client.
type BehavioralSample struct {
    T         int64   // timestamp offset from challenge start (ms)
    X         float32 // normalised [0,1]
    Y         float32 // normalised [0,1]
    EventType string  // "move" | "click" | "scroll"
}

// ValidateResult is returned by the pipeline.
type ValidateResult struct {
    Pass        bool
    SignedToken string    // HMAC-signed JWT; non-empty only on Pass
    FailStage   int       // 0 = pass; 1-7 = failing stage
    FailReason  string    // machine-readable
    Escalate    bool      // true when stage 6 triggers secondary challenge
    FraudScore  float64   // BehavioralScorer output [0,1]; lower = more human
}

// Validator runs the 7-stage validation pipeline.
type Validator interface {
    Validate(ctx context.Context, req ValidateRequest) ValidateResult
}

// BehavioralWeights holds the per-signal weights used by the scorer.
// All four weights should sum to 1.0.
type BehavioralWeights struct {
    Curvature float64 // weight for curvature-entropy fraud contribution
    Fitts     float64 // weight for Fitts's-Law-deviation fraud contribution
    Accel     float64 // weight for acceleration-variance fraud contribution
    Pause     float64 // weight for post-click-pause fraud contribution
}

// DefaultWeights returns the empirically chosen default signal weights.
func DefaultWeights() BehavioralWeights

// BehavioralScorer scores a slice of behavioral samples.
type BehavioralScorer interface {
    Score(samples []BehavioralSample) float64
}

// NewBehavioralScorer returns a scorer using the supplied weights.
func NewBehavioralScorer(w BehavioralWeights) BehavioralScorer

// New returns a Validator. m may be nil (metrics are skipped when nil).
func New(cfg *config.Config, pool PoolReader, nonces NonceConsumer, m *metrics.MetricsCollector) Validator
```

---

### `internal/metrics`

```go
// MetricsSnapshot is a point-in-time metrics reading.
type MetricsSnapshot struct {
    ActiveSessions  int64
    TotalSessions   int64
    PassRate        float64       // fraction of validations that passed [0, 1]
    FailRate        float64       // fraction that failed
    EscalateRate    float64       // fraction that were escalated
    FraudScoreP50   float64       // median fraud score
    FraudScoreP95   float64
    FraudScoreP99   float64
    PoolEpoch       uint64
    PoolAge         time.Duration // time since last pool swap
    Uptime          time.Duration // time since collector creation
    Timestamp       int64         // Unix milliseconds
}

// MetricsCollector aggregates counters and gauges.
type MetricsCollector struct { /* ... */ }

func NewCollector() *MetricsCollector
```

---

### `internal/console/auth`

```go
// ConsoleSession represents an authenticated admin session.
type ConsoleSession struct {
    Token     string
    UserID    string
    Username  string
    Role      string    // "admin" | "superadmin"
    CSRFToken string
    CreatedAt time.Time
    ExpiresAt time.Time
}

// AuthHandler provides HTTP handlers and middleware for console auth.
type AuthHandler interface {
    // LoginHandler handles POST /console/login.
    LoginHandler() http.HandlerFunc
    // LogoutHandler handles POST /console/logout.
    LogoutHandler() http.HandlerFunc
    // Middleware validates session cookie and CSRF on state-changing requests.
    Middleware(next http.Handler) http.Handler
    // RequireRole returns middleware that enforces a minimum role.
    RequireRole(role string) func(http.Handler) http.Handler
}
```

---

### `internal/console/api`

```go
// ConsoleAPIHandler registers all /console/api/* routes.
type ConsoleAPIHandler interface {
    // RegisterRoutes mounts all routes onto mux under /console/api/.
    RegisterRoutes(mux *http.ServeMux, auth AuthHandler)
}
```

---

### `internal/console/ws`

```go
// WSBroadcaster fans out messages to connected admin WebSocket clients.
type WSBroadcaster interface {
    // ServeWS handles GET /console/ws upgrade requests.
    ServeWS(w http.ResponseWriter, r *http.Request)
    // Broadcast sends a JSON message to all connected clients.
    // Uses drop-on-full semantics — never blocks.
    Broadcast(msg any)
    // Stop shuts down the broadcaster and closes all connections.
    Stop()
}
```

---

### `internal/console/store`

```go
// AdminUser represents a console administrator account.
type AdminUser struct {
    ID          string
    Username    string
    BcryptHash  string
    Role        string     // "admin" | "superadmin"
    FailCount   int
    LockedUntil *time.Time
    Disabled    bool
    CreatedAt   time.Time
    UpdatedAt   time.Time
}

// AdminStore persists admin accounts in a JSON file (admins.json).
type AdminStore interface {
    Create(username, bcryptHash, role string) (*AdminUser, error)
    Get(id string) (*AdminUser, error)
    GetByUsername(username string) (*AdminUser, error)
    List() ([]*AdminUser, error)
    UpdatePassword(id, bcryptHash string) error
    Disable(id string) error
    IncrementFailCount(id string) (int, error)
    LockUntil(id string, until time.Time) error
    ResetFailCount(id string) error
    Close() error
}
```

---

### `internal/console/audit`

```go
// AuditEntry records one admin action.
type AuditEntry struct {
    Timestamp time.Time
    Actor     string
    Action    string
    Target    string
    Result    string
    RemoteIP  string
    Details   map[string]any
}

// AuditLog is an append-only log of admin actions.
type AuditLog interface {
    Append(entry AuditEntry) error
    // Recent returns up to n entries from the in-memory ring buffer (newest first).
    Recent(n int) []AuditEntry
}
```

---

## 2. CAPTCHA HTTP API

### `POST /offer`

Initiate a CAPTCHA session. Subject to rate limiting (default 10 req/min per IP).

**Request body** (`application/json`):
```json
{
  "sdp":  "<SDP offer string>",
  "type": "offer"
}
```

**Response 200** (`application/json`):
```json
{
  "sdp":       "<SDP answer string>",
  "type":      "answer",
  "sessionID": "<uuid>",
  "expiresAt": 1711234567
}
```

**Error responses**:
| Status | Condition |
|---|---|
| 400 | Malformed JSON or invalid SDP |
| 429 | Rate limit exceeded; `Retry-After` header set |
| 500 | Internal error (pool unavailable, etc.) |

---

### `GET /healthz`

Liveness probe. Always returns 200 if the process is running.

**Response 200**:
```json
{ "status": "ok" }
```

---

### `GET /readyz`

Readiness probe. Returns 200 only after pool is loaded and server is accepting connections.

**Response 200**:
```json
{ "status": "ready" }
```

**Response 503**:
```json
{ "status": "not ready", "reason": "<description>" }
```

---

## 3. Admin Console HTTP API

All endpoints under `/console/api/*` require a valid `lsdc_session` cookie.
State-changing endpoints require `X-CSRF-Token` header.

### `POST /console/login`

**Request** (`application/json`):
```json
{ "username": "admin", "password": "s3cr3t" }
```

**Response 303**: redirect to `/console/dashboard`; sets `lsdc_session` cookie and `X-CSRF-Token` header.

**Response 401**: invalid credentials or account locked.

---

### `POST /console/logout`

**Response 303**: redirect to `/console/login`; clears `lsdc_session` cookie.

---

### `GET /console/ws`

WebSocket upgrade. See WebSocket message types section.

---

### `GET /console/api/dashboard`

**Response 200**:
```json
{
  "activeSessions":    42,
  "validationsPerSec": 3.7,
  "passRate":          0.91,
  "poolEpoch":         7,
  "timestamp":         1711234567000
}
```

---

### `GET /console/api/sessions`

**Response 200**:
```json
{
  "sessions": [
    {
      "id":         "<uuid>",
      "clientIP":   "1.2.3.4",
      "createdAt":  1711234500,
      "expiresAt":  1711234530,
      "poolEpoch":  7,
      "state":      "active"
    }
  ],
  "total": 42
}
```

---

### `GET /console/api/sessions/{id}`

**Response 200**: single `SessionSnapshot` object (same fields as above).

**Response 404**: session not found.

---

### `POST /console/api/sessions/{id}/terminate`

**Response 200**:
```json
{ "terminated": true }
```

**Response 404**: session not found.

---

### `GET /console/api/pool`

**Response 200** (`PoolStatus`):
```json
{
  "epoch":      7,
  "path":       "/data/pool/v2",
  "frameCount": 3000,
  "swapPending": false
}
```

---

### `POST /console/api/pool/swap`

**Request**:
```json
{ "newPoolPath": "/data/pool/v3" }
```

**Response 202**:
```json
{ "message": "swap enqueued", "currentEpoch": 7 }
```

**Response 409**: swap already in progress.

---

### `GET /console/api/config`

**Response 200**: current `Config` snapshot (sensitive fields omitted).

---

### `PUT /console/api/config`

**Request**: partial config object with updatable fields only.

**Response 200**: updated config snapshot.

**Response 422**: validation error with field details.

---

### `GET /console/api/audit-log`

**Query params**: `?limit=50&offset=0`

**Response 200**:
```json
{
  "entries": [ { "timestamp": "...", "actor": "...", "action": "...", "target": "...", "result": "...", "remoteIP": "..." } ],
  "total": 1234
}
```

---

### `GET /console/api/admins`

**Response 200**:
```json
{
  "admins": [
    { "id": "...", "username": "...", "role": "admin", "createdAt": "...", "locked": false }
  ]
}
```

---

### `POST /console/api/admins`

Requires `superadmin` role.

**Request**:
```json
{ "username": "newadmin", "password": "hunter2hunter2", "role": "admin" }
```

**Response 201**: created `AdminUser` (no bcrypt hash).

---

### `PUT /console/api/admins/{id}/disable`

Requires `superadmin` role. Sets account inactive.

**Response 200**: `{ "disabled": true }`

---

### `PUT /console/api/admins/{id}/reset-password`

Requires `superadmin` role.

**Request**:
```json
{ "newPassword": "newpassword123" }
```

**Response 200**: `{ "updated": true }`

---

## 4. WebSocket Message Types

All messages: `{ "type": "<type>", "data": { ... } }`

| Type | Direction | Data fields |
|---|---|---|
| `metrics` | server→client | `activeSessions int64`, `totalSessions int64`, `passRate float64`, `failRate float64`, `escalateRate float64`, `fraudScoreP50/P95/P99 float64`, `poolEpoch uint64`, `poolAge duration`, `uptime duration`, `timestamp int64` |
| `session_terminated` | server→client | `sessionID string`, `actor string`, `timestamp int64` |
| `pool_swapped` | server→client | `newEpoch uint64`, `path string`, `timestamp int64` |
| `config_changed` | server→client | `diff map[string]any`, `actor string`, `timestamp int64` |
| `admin_event` | server→client | `action string`, `target string`, `actor string`, `timestamp int64` |

---

## 5. DataChannel Wire Formats

All messages are UTF-8 JSON sent over the WebRTC data channel named `"captcha"`.

### `SessionMeta` (server → browser, on channel open)
```json
{
  "type":        "challenge",
  "sessionID":   "<uuid>",
  "nonce":       "<32-byte hex>",
  "targetFrame": 47,
  "poolEpoch":   7
}
```

### `VerifyMessage` (browser → server)
```json
{
  "type":          "response",
  "nonce":         "<32-byte hex>",
  "reportedFrame": 47,
  "clickX":        0.512,
  "clickY":        0.331,
  "timingSamples": [1200, 1450, 1680],
  "behavioral": [
    { "t": 200,  "x": 0.12, "y": 0.34, "eventType": "move" },
    { "t": 1200, "x": 0.51, "y": 0.33, "eventType": "click" }
  ]
}
```

### `VerifyResult` (server → browser)
```json
{
  "type":    "result",
  "pass":    true,
  "token":   "<HMAC-signed JWT>",
  "reason":  "",
  "escalate": false
}
```

On failure:
```json
{
  "type":    "result",
  "pass":    false,
  "token":   "",
  "reason":  "frame_out_of_tolerance",
  "escalate": false
}
```

---

## 6. Binary Formats

### `.h264` pool file

A flat byte stream of concatenated H.264 Annex-B NAL units with no additional
framing. Each NALU begins with a 4-byte start code `\x00\x00\x00\x01`. The
corresponding `.idx` file provides byte offsets for random access.

### `.idx` index file — `IndexRecord` (24 bytes, little-endian)

```
Offset  Size  Type     Field           Description
------  ----  -------  --------------  ------------------------------------------
0       8     uint64   ByteOffset      Byte offset of NALU in paired .h264 file
8       4     uint32   NaluLength      Byte length of NALU (excluding start code)
12      4     float32  LuminanceDelta  CIELAB DeltaL* of the Perlin pulse (signed)
16      4     uint32   CRC32           CRC32 of NALU bytes (IEEE polynomial)
20      4     uint32   Reserved        Zero — reserved for future use
```

Total record size: **24 bytes**. Frame N is at byte offset `N * 24` in the `.idx` file.

---

## 7. Config Schema — `lsdc.yaml`

```yaml
# Maximum concurrent CAPTCHA sessions.
# Type: int, default: 10000, range: [1, 1000000]
max_sessions: 10000

# Duration of each CAPTCHA session before forced expiry.
# Type: duration string, default: "30s", range: ["10s", "120s"]
session_ttl: "30s"

# ICE negotiation timeout before peer connection is closed.
# Type: int (seconds), default: 5, range: [1, 30]
ice_timeout_sec: 5

# Data channel open timeout.
# Type: int (seconds), default: 3, range: [1, 10]
dc_open_timeout_sec: 3

# Drain timeout before force-closing sessions on pool swap.
# Type: int (seconds), default: 35, range: [10, 120]
force_drain_sec: 35

# Scheduled pool swap interval.
# Type: int (minutes), default: 10, range: [1, 1440]
pool_swap_interval_min: 10

# Perlin noise octave count for frame rendering.
# Type: int, default: 4, range: [1, 8]
noise_octaves: 4

# Perlin noise persistence (amplitude decay per octave).
# Type: float, default: 0.5, range: [0.1, 0.9]
noise_persistence: 0.5

# Frame tolerance window for temporal validation (±N frames).
# Type: int, default: 2, range: [1, 5]
tolerance_frames: 2

# BehavioralScorer pass threshold. Scores above this value trigger escalation.
# Type: float, default: 0.70, range: [0.50, 0.99]
behavior_threshold: 0.70

# Per-IP rate limit for /offer requests (per minute).
# Type: int, default: 10, range: [1, 1000]
rate_limit_per_min: 10

# Per-session DataChannel message rate limit.
# Type: int, default: 10, range: [1, 1000]
dc_msg_rate_limit: 10

# Behavioral scorer signal weights (must sum to 1.0).
# Tuned via `go run ./cmd/calibrate --optimize` against a labeled corpus.
behavioral_weight_curvature: 0.25
behavioral_weight_fitts:     0.35
behavioral_weight_accel:     0.25
behavioral_weight_pause:     0.15
```

---

## 8. Admin Data Models

### `AdminUser`
```json
{
  "id":          "usr_abc123",
  "username":    "admin",
  "role":        "admin",
  "failCount":   0,
  "locked":      false,
  "lockedUntil": null,
  "createdAt":   "2026-03-24T00:00:00Z",
  "updatedAt":   "2026-03-24T00:00:00Z"
}
```

### `AuditEntry`
```json
{
  "timestamp": "2026-03-24T12:34:56.789Z",
  "actor":     "admin",
  "action":    "session_terminate",
  "target":    "sess_abc123",
  "result":    "success",
  "remoteIP":  "10.0.0.5",
  "details":   {}
}
```

### `SessionSnapshot`
```json
{
  "id":        "sess_abc123",
  "clientIP":  "1.2.3.4",
  "userAgent": "Mozilla/5.0 ...",
  "createdAt": 1711234500,
  "expiresAt": 1711234530,
  "poolEpoch": 7,
  "state":     "active"
}
```

### `MetricsSnapshot`
```json
{
  "activeSessions":  42,
  "totalSessions":   1024,
  "passRate":        0.91,
  "failRate":        0.07,
  "escalateRate":    0.02,
  "fraudScoreP50":   0.21,
  "fraudScoreP95":   0.68,
  "fraudScoreP99":   0.89,
  "poolEpoch":       7,
  "poolAge":         "4m32s",
  "uptime":          "1h12m05s",
  "timestamp":       1711234567000
}
```

### `PoolStatus`
```json
{
  "epoch":       7,
  "path":        "/data/pool/v2",
  "frameCount":  3000,
  "swapPending": false
}
```

---

## 9. ValidateRequest Struct

`ValidateRequest` is the single struct passed into the Validator pipeline.
It carries all data the validator needs, so `internal/validate` never imports
`internal/session` (preventing a circular dependency).

```go
type ValidateRequest struct {
    // Session identity
    SessionID  string
    PoolEpoch  uint64  // stamped at session creation — immutable

    // Stage 1: nonce
    Nonce string

    // Stage 3 + 4: temporal
    ReportedFrame uint32
    RTT           int64  // RTCP round-trip time in ms — never a fixed constant

    // Stage 5: spatial
    ClickX float32  // normalised [0,1] relative to video width
    ClickY float32  // normalised [0,1] relative to video height

    // Stage 6: behavioral
    TimingSamples     []int64
    BehavioralSamples []BehavioralSample
}
```

The caller (`DataChannelHandler`) resolves the session from `SessionStore`,
extracts `PoolEpoch` and other session fields, then constructs a
`ValidateRequest` before calling `Validator.Validate`. The validator receives
only a plain value — no store reference.
