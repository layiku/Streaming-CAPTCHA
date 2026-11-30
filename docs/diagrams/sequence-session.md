> **Language:** **English** | [简体中文](../zh-CN/diagrams/sequence-session.md)

# LSDC Sequence Diagrams: Session Lifecycle

Timing constants referenced throughout:
- **ICE timeout**: 5s — peer connection is closed if ICE completes no candidate pair
- **DataChannel open timeout**: 3s — session is torn down if data channel does not open
- **Max session duration**: 30s — hard cap; session is force-expired after 30s
- **Force-terminate deadline**: 35s — if context cancel does not clean up within 5s of
  session expiry, the server force-closes the peer connection

---

## SEQ-SESSION-1: Happy Path — Session Establishment

```mermaid
sequenceDiagram
    participant B as Browser
    participant SH as SignalingHandler
    participant RL as RateLimiter
    participant SS as SessionStore
    participant HC as HotColdPool
    participant NS as NonceStore
    participant WRS as WebRTCServer
    participant FP as FramePusher
    participant RR as RTCPReader
    participant DC as DataChannelHandler

    B->>SH: POST /offer {sdp, type:"offer"}
    SH->>RL: Check(clientIP)
    RL-->>SH: allowed

    SH->>SS: Create(clientIP, userAgent)
    SS->>HC: CurrentEpoch()
    HC-->>SS: epoch uint64
    SS->>NS: Reserve(sessionID)
    NS-->>SS: nonce string
    SS-->>SH: Session{id, nonce, poolEpoch, expiresAt}

    SH->>WRS: CreatePeerConnection(session, sdpOffer)
    activate WRS
    WRS->>WRS: Add video track (H.264)
    WRS->>WRS: Create data channel "captcha"
    WRS-->>SH: sdpAnswer, peerConn
    deactivate WRS

    SH-->>B: 200 {sdp:answer, sessionID, expiresAt}

    Note over B,WRS: ICE negotiation (timeout 5s)
    B->>WRS: ICE candidates (trickle)
    WRS->>B: ICE candidates (trickle)
    Note over B,WRS: DTLS handshake

    WRS->>DC: goroutine spawn(peerConn, session)
    WRS->>FP: goroutine spawn(peerConn, session, hotPool)
    activate FP
    FP->>RR: goroutine spawn(peerConn.RTCP)

    Note over B,DC: DataChannel open (timeout 3s)
    DC->>B: DataChannel msg: {type:"challenge", sessionID, nonce, targetFrame, poolEpoch}

    Note over FP,B: FramePusher running @ 10 FPS (max 30s)
    FP->>HC: RLock + Read(fileID, frameIndex)
    HC-->>FP: []byte NALU (mmap slice)
    FP->>B: RTP packets (video track)
    RR->>FP: RTCP feedback (RTT measurement)
```

---

## SEQ-SESSION-2: Rate Limit Rejection

```mermaid
sequenceDiagram
    participant B as Browser
    participant SH as SignalingHandler
    participant RL as RateLimiter

    loop First 10 requests (allowed)
        B->>SH: POST /offer
        SH->>RL: Check(clientIP)
        RL-->>SH: allowed
        SH-->>B: 200 SDP answer
    end

    B->>SH: POST /offer  (11th request)
    SH->>RL: Check(clientIP)
    RL-->>SH: denied (rate limit exceeded)
    SH-->>B: 429 Too Many Requests<br/>{retryAfter: int}
```

---

## SEQ-SESSION-3: Session Timeout and Teardown

```mermaid
sequenceDiagram
    participant SR as SessionReaper
    participant SS as SessionStore
    participant NS as NonceStore
    participant CTX as session context
    participant FP as FramePusher
    participant RR as RTCPReader
    participant DC as DataChannelHandler
    participant WRS as WebRTCServer
    participant B as Browser

    Note over SR: ticker fires every 5s
    SR->>SS: reapExpired()
    activate SR
    SS->>SS: find sessions where expiresAt < now (30s cap)
    SS->>CTX: context.Cancel(sessionID)
    deactivate SR

    Note over CTX: cancellation propagates
    CTX-->>FP: ctx.Done()
    CTX-->>DC: ctx.Done()

    activate FP
    FP->>FP: exit loop
    FP->>RR: signal stop (close channel)
    RR->>RR: exit RTCP read loop
    deactivate FP

    DC->>B: DataChannel close
    DC->>DC: exit loop

    Note over WRS: all goroutines exited
    WRS->>WRS: PeerConnection.Close()
    WRS->>B: DTLS close_notify / ICE teardown

    SS->>SS: Remove(sessionID)
    NS->>NS: TTL-expire nonce (GC on next reap tick)

    Note over WRS: mmap refcount released<br/>(RLock dropped by FramePusher before exit)

    Note over WRS: force-terminate deadline 35s<br/>if goroutines still alive at t+35s,<br/>PeerConnection.Close() called unconditionally
```

---

## Timing annotation summary

| Timeout | Value | Enforced by | Action on expiry |
|---|---|---|---|
| ICE negotiation | 5s | `WebRTCServer` ICE deadline context | `PeerConnection.Close()`; session removed |
| DataChannel open | 3s | `DataChannelHandler` open-wait context | Session context cancelled; goroutines exit |
| Max session duration | 30s | `SessionStore` expiry field; `SessionReaper` ticker | Context cancel → full teardown sequence |
| Force-terminate deadline | 35s | Watchdog timer started at session create | `PeerConnection.Close()` unconditionally |
