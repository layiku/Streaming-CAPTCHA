# LSDC Architecture Specification

> **Language:** **English** | [简体中文](zh-CN/architecture.md)

## System context

LSDC (Live-Stream Dynamic Challenge) is a WebRTC-based CAPTCHA service that
defeats automated bots by challenging clients to respond to a live H.264 video
stream generated at request time. Because the video content is produced via 3D
Perlin noise and encodes session-specific temporal markers, a bot cannot replay
a recorded solution or predict the expected answer without real-time video
decoding capabilities.

### External actors and systems

| Actor / System | Direction | Description |
|---|---|---|
| Browser client | Inbound WebRTC + HTTP | Human user completing a CAPTCHA challenge embedded in a host website |
| Host website | Outbound JS embed | Loads the CAPTCHA widget and receives a signed pass token on success |
| Admin operator | Inbound HTTPS + WebSocket | Human managing the service via the web console |
| Container registry | Pull | Supplies the two Docker images at deploy time |
| Kubernetes cluster | Runtime | Runs the production workload; provides ConfigMap and Secret injection |
| TURN/STUN server | WebRTC ICE | External relay for NAT traversal (optional in dev mode) |

---

## Component inventory

### CAPTCHA components (15)

---

#### Config
- **Package path**: `internal/config`
- **Responsibility**: Load, validate, and expose all runtime configuration from
  environment variables and an optional YAML file.
- **Inputs**: Environment variables, `lsdc.yaml` file path
- **Outputs**: `Config` struct consumed by all other components at startup
- **Failure modes**: Panics at startup if `LSDC_CONSOLE_SECRET` is absent or
  shorter than 32 bytes; returns a descriptive error for any missing required
  field so the process exits before serving traffic.

---

#### NaluPool
- **Package path**: `internal/pool`
- **Responsibility**: Memory-map a directory of `.h264` + `.idx` files and
  provide random-access reads of individual NAL units by frame index.
- **Inputs**: Pool directory path, frame index requests `(fileID, frameIndex)`
- **Outputs**: Raw NAL unit byte slices (zero-copy from mmap region)
- **Failure modes**: Returns an error for out-of-range frame indices; CRC32
  mismatch on a read causes an error and the frame is skipped; mmap failure
  at startup is fatal.

---

#### HotColdPool
- **Package path**: `internal/pool`
- **Responsibility**: Manage two `NaluPool` instances (hot and cold) and execute
  atomic hot/cold swap so in-flight sessions are never interrupted.
- **Inputs**: Swap command from admin console, new pool directory path
- **Outputs**: `NaluPool` reference to current hot pool; swap-complete
  notification
- **Failure modes**: If the cold pool fails to load, the swap is aborted and the
  hot pool remains active; swap is serialised by a mutex so concurrent swap
  requests queue rather than corrupt state.

---

#### Renderer
- **Package path**: `internal/render`
- **Responsibility**: Generate a 320×240 CIELAB-colored Perlin-noise pixel frame
  for a given session seed and frame index.
- **Inputs**: Session seed (uint64), frame index (uint32), noise parameters
- **Outputs**: Raw YCbCr pixel buffer (320×240)
- **Failure modes**: Perlin library errors are treated as fatal for the frame;
  the producer discards the frame and logs the event.

---

#### Encoder
- **Package path**: `internal/encode`
- **Responsibility**: Encode a YCbCr pixel buffer to an H.264 Annex-B NAL unit
  at a fixed profile/level suitable for WebRTC (Baseline 3.0, 320×240, 10 FPS).
- **Inputs**: YCbCr pixel buffer, encoding parameters
- **Outputs**: H.264 Annex-B byte slice
- **Failure modes**: Encoding errors are returned to the caller; the producer
  logs and skips the frame.

---

#### Producer (cmd)
- **Package path**: `cmd/producer`
- **Responsibility**: Offline CLI tool that drives Renderer + Encoder in a
  pipelined fashion to pre-generate `.h264` + `.idx` pool files. A render
  goroutine fills a bounded channel (32-frame lookahead) while the main
  goroutine concurrently streams pixels to ffmpeg stdin, keeping peak RAM
  bounded regardless of total frame count.
- **Inputs**: CLI flags: output directory, seed, frame count
- **Outputs**: `pool.h264` and `pool.idx` written to the output directory
- **Failure modes**: Writes errors to stderr and exits non-zero.

---

#### SessionStore
- **Package path**: `internal/session`
- **Responsibility**: Create, retrieve, and expire CAPTCHA sessions; stamp each
  session with the current `pool_epoch` at creation time.
- **Inputs**: Session-create request (client IP, user agent); session-lookup by
  session ID
- **Outputs**: `Session` structs containing session ID, nonce, pool epoch,
  creation timestamp, expiry
- **Failure modes**: Expired sessions are rejected with a distinct error code;
  unknown session IDs return `ErrNotFound`; the store is bounded in size and
  evicts expired entries on a background ticker.

---

#### NonceStore
- **Package path**: `internal/session`
- **Responsibility**: Issue single-use nonces for sessions and invalidate them
  after first use to prevent replay attacks.
- **Inputs**: Nonce-issue request (session ID); nonce-consume request (nonce
  value)
- **Outputs**: Nonce string on issue; boolean consumed/rejected on consume
- **Failure modes**: Consuming an already-used nonce returns `ErrNonceReplayed`;
  nonces have a TTL matching the session expiry and are purged by the same
  background ticker as SessionStore.

---

#### Validator
- **Package path**: `internal/validate`
- **Responsibility**: Run the 7-stage validation pipeline against a client
  challenge response and return a signed pass token on success.
- **Inputs**: `ValidationRequest` (session ID, nonce, reported frame index,
  timing samples, behavioral signals)
- **Outputs**: `ValidationResult` (pass/fail, signed token, failure stage)
- **Failure modes**: Each of the 7 stages can independently fail; the first
  failing stage short-circuits the pipeline and records the failure reason in
  the audit log.

---

#### BehavioralScorer
- **Package path**: `internal/validate`
- **Responsibility**: Score client behavioral signals (mouse movement entropy,
  interaction timing variance) and produce a human-likelihood score.
- **Inputs**: `BehavioralSample` slice from the data channel
- **Outputs**: Float64 score in [0, 1]; pass/fail against a configured threshold
- **Failure modes**: Malformed samples are ignored with a warning; if fewer than
  the minimum required samples arrive, the stage fails with
  `ErrInsufficientSamples`.

---

#### WebRTCServer
- **Package path**: `internal/webrtc`
- **Responsibility**: Accept incoming WebRTC offer/answer exchanges, establish
  peer connections, and coordinate FramePusher and DataChannelHandler per
  session.
- **Inputs**: SDP offer from SignalingHandler; ICE candidates
- **Outputs**: SDP answer; established `PeerConnection` per session
- **Failure modes**: ICE timeout closes the peer connection and marks the session
  failed; the peer connection's goroutine is cancelled via context on session
  expiry.

---

#### SignalingHandler
- **Package path**: `internal/webrtc`
- **Responsibility**: HTTP handler for the `/signal` endpoint; unmarshals SDP
  offers and ICE candidates and passes them to WebRTCServer.
- **Inputs**: HTTP POST with JSON body containing SDP or ICE candidate
- **Outputs**: HTTP response with SDP answer or acknowledgement
- **Failure modes**: Malformed JSON returns HTTP 400; session not found returns
  HTTP 404; internal WebRTC errors return HTTP 500.

---

#### FramePusher
- **Package path**: `internal/webrtc`
- **Responsibility**: Per-session goroutine that reads NAL units from the hot
  NaluPool at 10 FPS and writes them to the WebRTC video track.
- **Inputs**: Hot `NaluPool` reference, session seed, frame schedule (ticker)
- **Outputs**: RTP packets on the peer connection video track
- **Failure modes**: Pool read errors are logged and the frame is skipped;
  track write errors (e.g. peer disconnected) cause the goroutine to exit and
  signal session termination.

---

#### DataChannelHandler
- **Package path**: `internal/webrtc`
- **Responsibility**: Per-session goroutine that manages the WebRTC data channel,
  sends challenge parameters to the client, and receives behavioral samples and
  the final challenge response.
- **Inputs**: Established data channel; challenge parameters from SessionStore
- **Outputs**: `BehavioralSample` slices forwarded to Validator; challenge
  response event
- **Failure modes**: Malformed messages are ignored; channel close triggers
  session cleanup.

---

#### HealthHandler
- **Package path**: `internal/health`
- **Responsibility**: Serve `/healthz` (liveness) and `/readyz` (readiness)
  endpoints for Kubernetes probes.
- **Inputs**: HTTP GET requests; internal readiness flag
- **Outputs**: HTTP 200 with JSON body on pass; HTTP 503 on not-ready
- **Failure modes**: Never fatal; always returns a valid HTTP response.

---

### Console components (6)

---

#### AuthHandler
- **Package path**: `internal/console`
- **Responsibility**: Handle admin login/logout, issue and validate signed session
  cookies using `LSDC_CONSOLE_SECRET`, enforce CSRF tokens on all
  state-changing requests.
- **Inputs**: HTTP login form (username + password); session cookie on subsequent
  requests
- **Outputs**: Signed session cookie on success; CSRF token in response header
- **Failure modes**: Invalid credentials return HTTP 401; CSRF mismatch returns
  HTTP 403; bcrypt cost is always ≥ 12.

---

#### ConsoleAPIHandler
- **Package path**: `internal/console`
- **Responsibility**: REST API for the admin console: session listing, pool swap
  trigger, metrics snapshot, admin user management.
- **Inputs**: Authenticated HTTP requests from the React frontend
- **Outputs**: JSON responses
- **Failure modes**: Unauthenticated requests return HTTP 401; invalid payloads
  return HTTP 422; every state-changing call writes an audit log entry.

---

#### WSBroadcaster
- **Package path**: `internal/console`
- **Responsibility**: Maintain a registry of active WebSocket connections from
  admin console clients and fan-out live metrics and event messages.
- **Inputs**: Metrics snapshots from MetricsCollector (via channel); new
  WebSocket upgrade requests
- **Outputs**: JSON frames pushed to all connected clients
- **Failure modes**: Dead connections are detected by write errors and removed
  from the registry; the broadcaster never blocks on a slow client (uses
  buffered channels with drop-on-full semantics).

---

#### AdminStore
- **Package path**: `internal/console`
- **Responsibility**: Persist admin user accounts (username, bcrypt hash, role)
  to a SQLite database; seed the initial admin account on first run.
- **Inputs**: User-create, update, delete, and lookup requests
- **Outputs**: `AdminUser` structs; error on constraint violations
- **Failure modes**: Database errors are returned to the caller; if the seed user
  already exists, seeding is a no-op; bcrypt cost is enforced at write time.

---

#### AuditLog
- **Package path**: `internal/console`
- **Responsibility**: Append a structured audit log entry (actor, action,
  target, timestamp, result) for every admin action.
- **Inputs**: `AuditEntry` structs from AuthHandler and ConsoleAPIHandler
- **Outputs**: Append-only log file (JSON Lines); in-memory ring buffer for
  live display in console
- **Failure modes**: Log write errors are reported to stderr but never
  propagate to the caller; the ring buffer is bounded and drops oldest entries
  on overflow.

---

#### MetricsCollector
- **Package path**: `internal/metrics`
- **Responsibility**: Aggregate per-second counters and gauges (active sessions,
  validations/s, pass rate, pool epoch) and publish snapshots to WSBroadcaster.
- **Inputs**: Increment/gauge calls from SessionStore, Validator, HotColdPool
- **Outputs**: `MetricsSnapshot` structs on a 1-second ticker channel
- **Failure modes**: Counter increments are atomic and never block; a stopped
  collector silently discards incoming increments.

---

## Deployment units

### Binaries

| Binary | Package | Description |
|---|---|---|
| `server` | `cmd/server` | Main server: WebRTC CAPTCHA engine + admin console, single HTTP listener |
| `producer` | `cmd/producer` | Offline pool generator; not run in production containers |

### Docker images

| Image | Base | Contents | Runs as |
|---|---|---|---|
| `lsdc-server` | `gcr.io/distroless/static:nonroot` | `server` binary + pool files | UID 65534 (nobody) |
| `lsdc-producer` | `gcr.io/distroless/static:nonroot` | `producer` binary | UID 65534 (nobody) |

### Kubernetes resources

| Resource | Kind | Description |
|---|---|---|
| `lsdc` | Deployment | 2+ replicas of `lsdc-server`; HPA on CPU |
| `lsdc` | Service | ClusterIP on port 8099 |
| `lsdc` | Ingress | TLS termination, path `/` to lsdc Service |
| `lsdc-config` | ConfigMap | Non-secret env vars: `LSDC_ADDR`, `LSDC_CONFIG`, `LSDC_POOL_PATH`, `LSDC_DATA_PATH` |
| `lsdc-secrets` | Secret | `LSDC_CONSOLE_SECRET`, `LSDC_ADMIN_SEED_USER`, `LSDC_ADMIN_SEED_PASS` |
| `lsdc-pool` | PersistentVolumeClaim | ReadWriteOnce volume holding `.h264`/`.idx` pool files (mounted read-only on server) |
| `lsdc-data` | PersistentVolumeClaim | ReadWriteOnce volume holding `admins.json` and `audit.log` |

---

## Concurrency model

All goroutines are started with a `context.Context` derived from a root context
cancelled on SIGTERM/SIGINT, ensuring clean shutdown.

| Goroutine | Quantity | Lifetime | Cancellation |
|---|---|---|---|
| HTTP server | 1 | Process lifetime | `server.Shutdown(ctx)` on root cancel |
| SessionStore expiry ticker | 1 | Process lifetime | Root context cancel |
| NonceStore expiry ticker | 1 (shared with SessionStore) | Process lifetime | Root context cancel |
| MetricsCollector ticker | 1 | Process lifetime | Root context cancel |
| WSBroadcaster fan-out loop | 1 | Process lifetime | Root context cancel |
| FramePusher | 1 per active session | Session lifetime | Session context cancel |
| DataChannelHandler | 1 per active session | Session lifetime | Session context cancel |
| WebRTC ICE/DTLS worker | 1 per active session (pion-managed) | Session lifetime | `PeerConnection.Close()` |
| HotColdPool swap worker | 0–1 (transient) | Duration of swap operation | Returns on completion or error |

**Synchronisation primitives used:**

- `sync.RWMutex` in HotColdPool to protect hot pool pointer during swap
- `sync.Map` in SessionStore and NonceStore for concurrent session access
- `sync/atomic` counters in MetricsCollector
- Buffered channels (drop-on-full) in WSBroadcaster to decouple producers from
  slow WebSocket clients

---

## Memory model

### mmap regions

Each `.h264` file in the pool is memory-mapped read-only at startup by
`NaluPool`. The mmap region lives for the lifetime of the `NaluPool` instance.
NAL unit slices returned by `NaluPool.Read` are sub-slices of the mmap region —
zero-copy, no allocation.

Callers **must not** retain the returned slice beyond the duration of a single
RTP write. After the slice is handed to pion's track writer it is copied into
the RTP packet, so the mmap region can be swapped out freely.

### Hot/cold pool lifetime

1. **Hot pool** (`NaluPool` H): mmap'd at startup (or after the first successful
   swap). Referenced by all active FramePushers via a pointer read under
   `RWMutex.RLock`.
2. **Cold pool** (`NaluPool` C): mmap'd by the swap worker. Not exposed to
   FramePushers until the swap commits.
3. **Swap commit**: The swap worker acquires `RWMutex.Lock`, atomically replaces
   H with C, increments `pool_epoch`, releases the lock. The old H is
   `munmap`'d after the lock is released. Any FramePusher that held an RLock
   before the swap continues to use the old mmap until it releases the lock
   (i.e., after writing the current frame), at which point re-acquisition of
   RLock returns the new hot pool pointer.

### Reference counting

No explicit reference counting is used. Safety is guaranteed by:
- `RWMutex` ensuring no reader holds a reference when the old mmap is released
- Frame slices being consumed (copied into RTP) before the lock is released

### Bounded memory structures

| Structure | Bound | Eviction policy |
|---|---|---|
| SessionStore | `LSDC_MAX_SESSIONS` (default 10 000) | Background ticker evicts expired entries |
| NonceStore | Co-bounded with SessionStore | Evicted with parent session |
| AuditLog ring buffer | 1 000 entries | Oldest entry dropped on overflow |
| WSBroadcaster send channel | 256 messages per client | Drop-on-full (slow clients lose events, not the server) |
