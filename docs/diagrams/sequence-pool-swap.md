> **Language:** **English** | [简体中文](../zh-CN/diagrams/sequence-pool-swap.md)

# LSDC Sequence Diagrams: Pool Swap Lifecycle

Key concepts:
- **refcount**: number of active FramePusher goroutines holding an RLock on the hot pool
- **epoch**: `uint64` counter incremented on every successful swap; stamped on each session at creation
- **drain timeout**: 35s window for in-flight sessions to finish before a forced drain
- **Munmap**: `syscall.Munmap` releases the old mmap region after all readers have dropped their RLocks
- **AuditLog**: every admin-initiated swap is recorded before the swap executes

---

## SEQ-POOL-1: Normal Swap Cycle (Scheduled)

```mermaid
sequenceDiagram
    participant T as 10min Timer
    participant SW as swapper goroutine
    participant HC as HotColdPool
    participant CP as ColdPool (NaluPool C)
    participant HP as HotPool (NaluPool H)
    participant FP as FramePushers (N)
    participant MC as MetricsCollector

    T->>SW: tick (10min interval)
    activate SW
    SW->>CP: pool.Load(newPoolDir)<br/>mmap all .h264/.idx files
    CP-->>SW: NaluPool C ready

    SW->>HC: RLock — refcount check
    HC-->>SW: refcount (N active readers)
    SW->>HC: RUnlock

    Note over SW,HC: Exclusive write lock window
        SW->>HC: Lock (exclusive write lock)
        Note over FP,HC: Existing RLock holders finish current frame read then release
        HC->>HC: atomicSwap: hotPtr = C
        HC->>HC: epoch++ (uint64)
        HC->>HC: Unlock


    HC->>MC: Set("pool.epoch", epoch)

    Note over HP: old hot pool (H) no longer reachable — wait for all pre-swap RLocks to drain    
    HC->>HC: wait refcount == 0<br/>(all pre-swap readers released)
    HC->>HP: syscall.Munmap(mmapRegion)
    HP-->>HC: old mmap released    
    Note over HP: NaluPool H eligible for GC

    deactivate SW
    SW->>T: reset timer (next swap in 10min)
```

---

## SEQ-POOL-2: Swap with Active Sessions (Drain Handling)

```mermaid
sequenceDiagram
    participant SW as swapper goroutine
    participant HC as HotColdPool
    participant FP as FramePushers (active)
    participant SS as SessionStore
    participant CTX as session contexts
    participant HP as HotPool (old)

    activate SW

    Note over SW,HC: Exclusive write lock window
    SW->>HC: Lock (exclusive write lock)
    HC->>HC: atomicSwap: hotPtr = C
    HC->>HC: epoch++
    HC->>HC: Unlock

    Note over HC,FP: Pre-swap FramePushers still hold RLocks<br/>on old mmap region (NaluPool H)

    SW->>SW: start drain timeout (35s)

    loop poll refcount every 100ms
        SW->>HC: refcount check
        HC-->>SW: refcount > 0 (sessions still active)
    end

    Note over SW: drain timeout 35s elapsed — refcount still > 0, force drain
    SW->>SS: ListSessionsOlderThan(maxAge=30s)
    SS-->>SW: stale session IDs[]

    loop for each stale session
        SW->>CTX: context.Cancel(sessionID)
        CTX-->>FP: ctx.Done() → FramePusher exits<br/>RLock released        
    end

    SW->>HC: refcount check
    HC-->>SW: refcount == 0

    SW->>HP: syscall.Munmap(mmapRegion)
    HP-->>SW: old mmap released
    deactivate SW
```

---

## SEQ-POOL-3: Manual Swap Triggered from Admin Console

```mermaid
sequenceDiagram
    participant AB as Admin Browser
    participant CA as ConsoleAPIHandler
    participant AH as AuthHandler
    participant AL as AuditLog
    participant HC as HotColdPool
    participant SW as swapper goroutine
    participant WS as WSBroadcaster
    participant MC as MetricsCollector

    AB->>CA: POST /console/api/pool/swap<br/>{newPoolPath: "/data/pool-v2"}<br/>+ session cookie + X-CSRF-Token

    CA->>AH: ValidateCookie(cookie)
    AH-->>CA: admin identity ok
    CA->>AH: ValidateCSRF(token)
    AH-->>CA: CSRF ok

    CA->>AL: AuditLog.Append({actor, action:"pool.swap",<br/> target:newPoolPath, result:"pending"})

    CA->>HC: RequestSwap(newPoolPath)
    HC->>SW: signal swap channel (non-blocking send)
    HC-->>CA: swap enqueued

    CA-->>AB: 202 Accepted {message:"swap enqueued"}

    Note over SW: swapper goroutine wakes on signal
    activate SW
    SW->>SW: execute SEQ-POOL-1 (or SEQ-POOL-2<br/>if active sessions present)

    SW->>MC: Set("pool.epoch", newEpoch)
    MC->>WS: MetricsSnapshot (epoch updated)
    WS->>AB: WebSocket JSON<br/>{type:"metrics", data:{poolEpoch: newEpoch}}
    deactivate SW

    SW->>AL: AuditLog.Append({actor:"system",<br/> action:"pool.swap", result:"success",<br/> newEpoch: uint64})
```

---

## SEQ-POOL-4: Server Startup Pool Load

```mermaid
sequenceDiagram
    participant IC as Init Container<br/>(pool-copy job)
    participant PVC as PersistentVolumeClaim
    participant SV as lsdc server (main)
    participant PL as pool.Load()
    participant HC as HotColdPool
    participant HH as HealthHandler
    participant SW as swapper goroutine
    participant K8S as k8s kubelet

    IC->>PVC: copy .h264 + .idx files<br/>to LSDC_POOL_PATH
    IC-->>SV: init container exits 0<br/>(server container starts)

    Note over SV,HC: Server initialization
    
    SV->>SV: config.Load() — read env vars
    activate SV
    SV->>PL: pool.Load(LSDC_POOL_PATH)
    activate PL
    PL->>PL: open + mmap all .h264/.idx files
    PL->>PL: validate CRC32 on each .idx record
    PL-->>SV: NaluPool (hot)
    deactivate PL

    SV->>HC: HotColdPool.Initialize(hotPool, epoch=0)
    HC-->>SV: ready
    

    SV->>HH: setReady(true)
    deactivate SV
    HH-->>K8S: GET /readyz → 200 OK
    Note over K8S: kubelet marks pod Ready<br/>Service routes traffic to pod

    SV->>SW: goroutine spawn(swapper, 10min timer)
    Note over SW: swapper idle — waiting for timer<br/>or admin swap signal
```
