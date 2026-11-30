> **Language:** **English** | [简体中文](../zh-CN/diagrams/interaction.md)

# LSDC Interaction Diagrams

---

## ID-1: CAPTCHA Runtime Interactions

All runtime calls between CAPTCHA components. Labels show the mechanism:
function call, goroutine spawn, channel send, or WebRTC track write.

```mermaid
%% subgraph id["Title"] requires Mermaid v8.14+ for style directives
graph TD
    classDef client   fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef handler  fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage  fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef stream   fill:#E0F7FA,stroke:#00838F,color:#000
    classDef security fill:#F3E5F5,stroke:#6A1B9A,color:#000
    classDef monitor  fill:#FBE9E7,stroke:#BF360C,color:#000

    SH(SignalingHandler)
    WRS(WebRTCServer)
    SS[(SessionStore)]
    NS[(NonceStore)]
    HC[(HotColdPool)]
    FP[[FramePusher\ngoroutine/session]]
    DCH[[DataChannelHandler\ngoroutine/session]]
    VAL(Validator)
    BS(BehavioralScorer)
    MC[(MetricsCollector)]
    HH(HealthHandler)
    BR>Browser/Client]

    BR -->|HTTP POST /offer SDP| SH
    SH -->|fn: CreateSession| SS
    SS -->|fn: IssueNonce| NS
    SS -->|fn: Increment| MC
    SH -->|fn: CreatePeerConnection| WRS
    WRS -.->|goroutine spawn| FP
    WRS -.->|goroutine spawn| DCH
    WRS -->|SDP answer| BR

    FP ==>|fn: RLock + Read NALU| HC
    FP ==>|WebRTC track write| BR
    FP -->|fn: Increment| MC

    DCH -->|WebRTC DataChannel write\nchallenge params| BR
    BR -->|WebRTC DataChannel\nbehavioral samples| DCH
    BR -->|WebRTC DataChannel\nchallenge response| DCH
    DCH -->|fn: Validate| VAL
    VAL -->|fn: Score| BS
    VAL -->|fn: ConsumeNonce| NS
    VAL -->|fn: Increment| MC
    DCH ==>|WebRTC DataChannel write\npass token| BR

    subgraph swapper["swapper goroutine (0-1, transient)"]
        SW[[HotColdPool.BeginSwap]]
    end
    SW ==>|fn: Lock + swap pointer| HC
    HC -->|fn: Increment pool_epoch| MC

    subgraph sessionReaper["SessionReaper goroutine (1, process lifetime)"]
        SR[[SessionStore.reapExpired]]
    end
    SR -->|fn: Delete expired| SS
    SR -->|fn: Delete expired nonces| NS

    subgraph rtcpReader["RTCPReader goroutine (1/session, pion-managed)"]
        RR[[pion RTCP reader]]
    end
    RR ==>|RTCP feedback| FP

    HH -->|fn: ReadReady flag| WRS

    style swapper      fill:#B2EBF2,stroke:#00838F,stroke-width:2px
    style sessionReaper fill:#C8E6C9,stroke:#2E7D32,stroke-width:2px
    style rtcpReader   fill:#BBDEFB,stroke:#1565C0,stroke-width:2px

    class BR client
    class SH,WRS,HH handler
    class SS,NS,SR storage
    class HC,FP,DCH,SW,RR stream
    class VAL,BS security
    class MC monitor
```

---

## ID-2: Console Runtime Interactions

All runtime calls between admin console components, including the WebSocket
fan-out from WSBroadcaster to N connected admin browser clients.

```mermaid
graph TD
    classDef client  fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef handler fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef monitor fill:#FBE9E7,stroke:#BF360C,color:#000

    ABR>Admin Browser]
    AH(AuthHandler)
    AS[(AdminStore)]
    CA(ConsoleAPIHandler)
    AL[(AuditLog)]
    WS[[WSBroadcaster\ngoroutine/process]]
    MC[(MetricsCollector)]

    ABR -->|HTTPS POST /console/login| AH
    AH -->|fn: LookupUser| AS
    AH -->|fn: CompareHashAndPassword bcrypt| AS
    AH -->|fn: Append login event| AL
    AH ==>|signed cookie + CSRF token| ABR

    ABR -->|HTTPS + cookie + CSRF| CA
    CA -->|fn: ValidateCookie + CSRF| AH
    CA -->|fn: Append audit entry| AL
    CA -->|fn: LookupUser / CreateUser / UpdateUser / DeleteUser| AS

    MC -.->|channel: MetricsSnapshot 1s ticker| WS

    ABR -->|WebSocket upgrade GET /console/ws| WS
    WS -->|fn: register client conn| WS
    WS ==>|JSON frame fan-out\nWebSocket write × N| ABR

    class ABR client
    class AH,CA handler
    class AS storage
    class AL,MC,WS monitor
```

---

## ID-3: Cross-subsystem Interactions

Console components are **read-only** with respect to CAPTCHA internal state.
The only write operation permitted across the boundary is the pool swap command
and the force-terminate session operation, both gated by admin auth and audit.

```mermaid
%% subgraph id["Title"] requires Mermaid v8.14+ for style directives
graph TD
    classDef handler fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef stream  fill:#E0F7FA,stroke:#00838F,color:#000
    classDef monitor fill:#FBE9E7,stroke:#BF360C,color:#000

    subgraph consoleSub["Console subsystem"]
        CA(ConsoleAPIHandler)
        WS[[WSBroadcaster]]
    end

    subgraph captchaSub["CAPTCHA subsystem"]
        SS[(SessionStore)]
        NS[(NonceStore)]
        HC[(HotColdPool)]
        MC[(MetricsCollector)]
    end

    MC -.->|channel: MetricsSnapshot| WS

    CA -->|fn: ListSessions read-only| SS
    CA -->|fn: GetStats read-only| MC
    CA ==>|fn: ForceTerminate write — admin only| SS

    CA ==>|fn: BeginSwap write — admin only| HC

    style consoleSub fill:#BBDEFB,stroke:#1565C0,stroke-width:2px
    style captchaSub fill:#B2EBF2,stroke:#00838F,stroke-width:2px

    class CA handler
    class SS,NS storage
    class HC stream
    class MC,WS monitor
```

MetricsCollector observes CAPTCHA state passively:
- `SessionStore` calls `MC.Increment("sessions.created")` and
  `MC.Decrement("sessions.active")` on state changes.
- `HotColdPool` calls `MC.Set("pool.epoch", epoch)` after each swap.
- `Validator` calls `MC.Increment("validations.pass")` or
  `MC.Increment("validations.fail")` after each pipeline run.
- `FramePusher` calls `MC.Increment("frames.sent")` per frame.

MetricsCollector never reads from SessionStore, HotColdPool, or NonceStore
directly; it is purely an event sink.

---

## Cross-component invariants

### INV-1: `Session.PoolEpoch` is immutable after creation

`Session.PoolEpoch` is set once, atomically, inside `SessionStore.Create` by
reading `HotColdPool.CurrentEpoch()` under the pool's read lock. After the
session struct is written to the store it is never modified. Any code that reads
`Session.PoolEpoch` sees the epoch value that was active at session creation time.

### INV-2: Nonce is consumed at most once

`NonceStore.Consume(nonce)` is the **only** writer that marks a nonce as used.
It performs a compare-and-swap: the nonce transitions from state `issued` to
state `consumed` exactly once. Subsequent calls return `ErrNonceReplayed`.
No other component may update nonce state.

### INV-3: Only the `swapper` goroutine calls `HotColdPool.BeginSwap`

The swap operation acquires an exclusive write lock. To avoid deadlock and
epoch corruption, exactly one goroutine — the `swapper`, spawned transiently by
`ConsoleAPIHandler` in response to an admin swap command — may call
`HotColdPool.BeginSwap`. Concurrent swap requests are serialised by a mutex in
`HotColdPool`; the second request waits until the first completes.

### INV-4: Console API is read-only with respect to CAPTCHA session state

`ConsoleAPIHandler` may only call read operations on `SessionStore`
(`ListSessions`, `GetSession`) except for the explicitly privileged
`ForceTerminate` operation, which requires admin role and is audit-logged.
Console handlers never create sessions, issue nonces, or interact with
`NonceStore`.

### INV-5: `AuditLog` is append-only

`AuditLog` exposes only `Append(entry AuditEntry) error`. There are no
`Update`, `Delete`, or `Truncate` operations. The underlying storage (JSON
Lines file) is opened with `O_APPEND` flag. The in-memory ring buffer used for
live display in the console is populated by the same append path and is
read-only from the API side.

---

## Error propagation

| Component | Error source | Propagation path | Outcome |
|---|---|---|---|
| `Config` | Missing/invalid env var | `config.Load()` returns error → `main()` logs and calls `os.Exit(1)` | Process does not start |
| `NaluPool` | CRC32 mismatch on read | Returns `ErrCRCMismatch` → `FramePusher` logs, skips frame, continues | Single frame dropped |
| `NaluPool` | mmap failure at open | Returns error → `HotColdPool` aborts swap, logs, hot pool unchanged | Swap fails; hot pool intact |
| `HotColdPool` | Cold pool load failure | Returns error → `ConsoleAPIHandler` returns HTTP 500; `AuditLog` records failure | Swap rejected; client sees error |
| `FramePusher` | Track write failure (peer gone) | Returns error → goroutine exits, cancels session context | Session torn down |
| `DataChannelHandler` | Malformed JSON from client | Logs warning, ignores message, waits for next | No session impact |
| `DataChannelHandler` | Channel closed by client | Goroutine exits, cancels session context | Session torn down |
| `Validator` (any stage) | Stage failure | Returns `ValidationResult{Pass: false, FailStage: N}` → DataChannelHandler sends fail token | Client challenge fails |
| `NonceStore` | `ErrNonceReplayed` | Returned to `Validator` → Validator fails stage 2 (nonce check) | Challenge fails; replay blocked |
| `SessionStore` | Session expired | Returns `ErrSessionExpired` → caller returns HTTP 404 or closes WebRTC connection | Request rejected |
| `AuthHandler` | bcrypt mismatch | Returns HTTP 401; `AuditLog` records failed login attempt | Login rejected |
| `AdminStore` | DB write error | Returns error → `ConsoleAPIHandler` returns HTTP 500; `AuditLog` records failure | Admin action fails safely |
| `AuditLog` | File write error | Logs to stderr; **does not propagate** to caller | Audit entry lost; service continues |
| `WSBroadcaster` | WebSocket write error (slow client) | Removes client from registry, closes connection | Client disconnected; others unaffected |
| `HealthHandler` | Any internal check fails | Sets readiness flag false → `/readyz` returns 503 | k8s stops routing traffic to pod |
