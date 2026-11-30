> **Language:** **English** | [简体中文](../zh-CN/diagrams/dataflow.md)

# LSDC Data Flow Diagrams

---

## DFD-1: Offline Producer Pipeline

```mermaid
graph TD
    classDef client  fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef stream  fill:#E0F7FA,stroke:#00838F,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000

    A>FrameParams\nseed · frameIdx · noiseParams] --> B(Renderer)
    B --> C[image.RGBA\n320×240 pixel buffer]
    C --> D(Encoder)
    D ==> E["[]byte — H.264 Annex-B NALU"]
    E --> F(PoolWriter)
    F --> G[".h264 file\n(PVC)"]
    F --> H[".idx file\n(PVC)"]

    class A client
    class B,C,D,E,F stream
    class G,H storage
```

The offline `producer` binary iterates over a seed list and a frame count,
calling Renderer and Encoder for each frame, then writing the results to disk.
No network I/O occurs; the output files are later mounted into the server
container via a PersistentVolumeClaim.

---

## DFD-2: Online CAPTCHA Pipeline

```mermaid
graph TD
    classDef client   fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef handler  fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage  fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef stream   fill:#E0F7FA,stroke:#00838F,color:#000
    classDef security fill:#F3E5F5,stroke:#6A1B9A,color:#000

    A>Browser] -->|HTTP POST /offer\nSDP offer JSON| B(SignalingHandler)
    B -->|CreateSession req| C[(SessionStore)]
    C -->|Session\nsessionID · nonce · poolEpoch| B
    B -->|SDP offer + session ctx| D(WebRTCServer)
    D -->|SDP answer JSON| A
    D -.->|goroutine spawn| E[[FramePusher]]
    D -.->|goroutine spawn| F[[DataChannelHandler]]
    E -->|NaluPool.Read\nfileID · frameIndex| G[(HotColdPool)]
    G ==>|"[]byte NALU (mmap slice)"| E
    E ==>|RTP packets| A
    F -->|challenge params JSON| A
    A -->|behavioral samples JSON\nvia DataChannel| F
    A -->|challenge response JSON\nvia DataChannel| F
    F -->|ValidationRequest| H(Validator)
    H -->|IssueNonce / ConsumeNonce| I[(NonceStore)]
    H -->|ValidationResult| F
    F ==>|signed pass token JSON| A

    class A client
    class B,D handler
    class C,I storage
    class E,F,G stream
    class H security
```

The online pipeline spans two concurrent per-session goroutines (FramePusher
and DataChannelHandler). FramePusher drives the video track at 10 FPS from the
mmap'd pool. DataChannelHandler handles all control messages. Validator runs
inline in the DataChannelHandler goroutine when the final response arrives.

---

## DFD-3: Pool Lifecycle

```mermaid
%% subgraph id["Title"] requires Mermaid v8.14+ for style directives
graph TD
    classDef client  fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef stream  fill:#E0F7FA,stroke:#00838F,color:#000
    classDef infra   fill:#ECEFF1,stroke:#546E7A,color:#000

    subgraph hotPool["Hot Pool (active)"]
        HP[(NaluPool H\nmmap region H)]
    end
    subgraph coldPool["Cold Pool (background)"]
        CP[(NaluPool C\nmmap region C)]
    end
    subgraph framePushers["FramePushers (N goroutines)"]
        FP1[[FramePusher 1]]
        FP2[[FramePusher 2]]
        FPN[[FramePusher N]]
    end

    FP1 ==>|RWMutex.RLock → read NALU| HP
    FP2 ==>|RWMutex.RLock → read NALU| HP
    FPN ==>|RWMutex.RLock → read NALU| HP

    ADM>Admin\nPool Swap Command] -->|load new pool dir| CP
    CP ==>|RWMutex.Lock\natomic pointer swap\n+pool_epoch++| HP
    HP -.->|munmap old region| OLD[Released mmap]

    style hotPool     fill:#B2EBF2,stroke:#00838F,stroke-width:2px
    style coldPool    fill:#CFD8DC,stroke:#546E7A,stroke-width:2px
    style framePushers fill:#BBDEFB,stroke:#1565C0,stroke-width:2px

    class ADM client
    class HP,FP1,FP2,FPN stream
    class CP,OLD infra
```

The swap is atomic: the write lock is held only for the pointer replacement.
Readers that entered before the lock acquire are unaffected; they finish their
current frame read, release the read lock, and pick up the new hot pool on the
next acquisition.

---

## DFD-4: Admin Console Data Flow

```mermaid
graph TD
    classDef client  fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef handler fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef stream  fill:#E0F7FA,stroke:#00838F,color:#000
    classDef monitor fill:#FBE9E7,stroke:#BF360C,color:#000

    AB>Admin Browser] -->|HTTPS POST /console/login\nusername · password| AH(AuthHandler)
    AH -->|bcrypt verify| AS[(AdminStore)]
    AS -->|AdminUser| AH
    AH ==>|signed session cookie\nCSRF token| AB

    AB -->|HTTPS + session cookie\nCSRF token in header| CA(ConsoleAPIHandler)
    CA -->|audit entry| AL[(AuditLog)]
    CA <-->|session list / stats| SS[(SessionStore)]
    CA -->|swap command| HC[(HotColdPool)]
    CA <-->|user CRUD| AS
    CA -->|metrics snapshot req| MC[(MetricsCollector)]

    MC -.->|MetricsSnapshot\n1-second ticker| WS[[WSBroadcaster]]
    WS ==>|JSON frame\nWebSocket| AB

    class AB client
    class AH,CA handler
    class AS,SS storage
    class HC stream
    class AL,MC,WS monitor
```

The admin console uses a cookie-based session (signed with HMAC-SHA256 using
`LSDC_CONSOLE_SECRET`) and CSRF double-submit tokens. Every state-changing API
call is logged to AuditLog before the response is sent. The WebSocket connection
delivers live metrics independently of the REST API calls.

---

## Data shapes

### DFD-1 arrows

| Arrow | Go type / wire format | Fields |
|---|---|---|
| FrameParams | `render.FrameParams` struct | `Seed uint64`, `FrameIndex uint32`, `NoiseOctaves int`, `NoisePersistence float64` |
| image.RGBA | `*image.NRGBA` | 320×240, 4 bytes/pixel (R,G,B,A), CIELAB-derived color |
| `[]byte` NALU | `[]byte` | H.264 Annex-B: 4-byte start code `\x00\x00\x00\x01` + NAL unit |
| `.h264` binary layout | flat byte stream | Concatenated Annex-B NALUs, no framing |
| `.idx` binary record | 20 bytes/frame | `FrameIndex uint32` · `Offset uint64` · `Length uint32` · `CRC32 uint32` |

### DFD-2 arrows

| Arrow | Go type / wire format | Fields |
|---|---|---|
| HTTP POST /offer body | JSON | `{"sdp": "<SDP string>", "type": "offer"}` |
| CreateSession request | `session.CreateRequest` struct | `ClientIP string`, `UserAgent string` |
| Session | `session.Session` struct | `ID string (UUID)`, `Nonce string`, `PoolEpoch uint64`, `CreatedAt time.Time`, `ExpiresAt time.Time` |
| SDP answer | JSON | `{"sdp": "<SDP string>", "type": "answer"}` |
| NaluPool.Read request | `pool.ReadRequest` struct | `FileID uint32`, `FrameIndex uint32` |
| NALU byte slice | `[]byte` | Sub-slice of mmap region (zero-copy) |
| RTP packets | pion `rtp.Packet` | SSRC, sequence number, timestamp (90 kHz clock), H.264 payload |
| Challenge params | JSON over DataChannel | `{"sessionID": "...", "nonce": "...", "targetFrame": uint32, "poolEpoch": uint64}` |
| Behavioral samples | JSON over DataChannel | `[{"t": int64, "x": float32, "y": float32, "eventType": string}]` |
| Challenge response | JSON over DataChannel | `{"nonce": "...", "reportedFrame": uint32, "timingSamples": [int64]}` |
| ValidationRequest | `validate.ValidationRequest` struct | `SessionID string`, `Nonce string`, `ReportedFrame uint32`, `TimingSamples []int64`, `BehavioralSamples []BehavioralSample` |
| IssueNonce / ConsumeNonce | internal store calls | key: `sessionID`, value: nonce string + expiry |
| ValidationResult | `validate.ValidationResult` struct | `Pass bool`, `SignedToken string`, `FailStage int`, `FailReason string` |
| Signed pass token | JSON over DataChannel | `{"token": "<HMAC-signed JWT>", "expiresAt": int64}` |

### DFD-3 arrows

| Arrow | Description |
|---|---|
| RWMutex.RLock → read NALU | Multiple concurrent readers; returns `[]byte` sub-slice of mmap |
| Load new pool dir | File-system open + mmap of all `.h264`/`.idx` files in directory |
| Atomic pointer swap | Single pointer write under exclusive lock; increments `pool_epoch uint64` |
| munmap old region | `syscall.Munmap` on old mmap slice; called after lock release |

### DFD-4 arrows

| Arrow | Go type / wire format | Fields |
|---|---|---|
| POST /console/login | JSON | `{"username": "...", "password": "..."}` |
| Signed session cookie | HTTP Set-Cookie | HMAC-SHA256 signed, `HttpOnly; Secure; SameSite=Strict` |
| CSRF token | HTTP response header `X-CSRF-Token` | Random 32-byte hex string, stored in session |
| ConsoleAPI request | JSON (varies by endpoint) | Authenticated via cookie; CSRF token in `X-CSRF-Token` header |
| AuditEntry | `console.AuditEntry` struct | `Timestamp time.Time`, `Actor string`, `Action string`, `Target string`, `Result string`, `RemoteIP string` |
| Session list | JSON array | `[{"id": "...", "clientIP": "...", "createdAt": int64, "poolEpoch": uint64, "state": string}]` |
| Swap command | `pool.SwapRequest` struct | `NewPoolPath string` |
| MetricsSnapshot | `metrics.Snapshot` struct | `ActiveSessions int`, `ValidationsPerSec float64`, `PassRate float64`, `PoolEpoch uint64`, `Timestamp int64` |
| WebSocket JSON frame | JSON | Same fields as `MetricsSnapshot`, envelope: `{"type": "metrics", "data": {...}}` |
