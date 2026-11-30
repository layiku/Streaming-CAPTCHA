> **语言：** [English](../../diagrams/sequence-session.md) | **简体中文**

# LSDC 时序图：会话生命周期

贯穿本文的超时与时间常量：
- **ICE 超时**：5s — 若 ICE 未能完成任何候选对协商，则关闭对等连接
- **DataChannel 打开超时**：3s — 若数据通道未能在 3s 内打开，则拆除会话
- **最大会话时长**：30s — 硬性上限；超过 30s 后强制过期
- **强制终止截止时间**：35s — 若会话过期后 5s 内上下文取消未能完成清理，服务端无条件强制关闭对等连接

---

## SEQ-SESSION-1：正常路径 — 会话建立

```mermaid
sequenceDiagram
    participant B as 浏览器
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
    RL-->>SH: 允许

    SH->>SS: Create(clientIP, userAgent)
    SS->>HC: CurrentEpoch()
    HC-->>SS: epoch uint64
    SS->>NS: Reserve(sessionID)
    NS-->>SS: nonce string
    SS-->>SH: Session{id, nonce, poolEpoch, expiresAt}

    SH->>WRS: CreatePeerConnection(session, sdpOffer)
    activate WRS
    WRS->>WRS: 添加视频轨道（H.264）
    WRS->>WRS: 创建数据通道 "captcha"
    WRS-->>SH: sdpAnswer, peerConn
    deactivate WRS

    SH-->>B: 200 {sdp:answer, sessionID, expiresAt}

    Note over B,WRS: ICE 协商（超时 5s）
    B->>WRS: ICE 候选（trickle）
    WRS->>B: ICE 候选（trickle）
    Note over B,WRS: DTLS 握手

    WRS->>DC: 启动 goroutine(peerConn, session)
    WRS->>FP: 启动 goroutine(peerConn, session, hotPool)
    activate FP
    FP->>RR: 启动 goroutine(peerConn.RTCP)

    Note over B,DC: DataChannel 打开（超时 3s）
    DC->>B: DataChannel 消息：{type:"challenge", sessionID, nonce, targetFrame, poolEpoch}

    Note over FP,B: FramePusher 以 10 FPS 推流（最长 30s）
    FP->>HC: RLock + Read(fileID, frameIndex)
    HC-->>FP: []byte NALU（mmap 切片）
    FP->>B: RTP 数据包（视频轨道）
    RR->>FP: RTCP 反馈（RTT 测量）
```

---

## SEQ-SESSION-2：限流拒绝

```mermaid
sequenceDiagram
    participant B as 浏览器
    participant SH as SignalingHandler
    participant RL as RateLimiter

    loop 前 10 次请求（允许）
        B->>SH: POST /offer
        SH->>RL: Check(clientIP)
        RL-->>SH: 允许
        SH-->>B: 200 SDP answer
    end

    B->>SH: POST /offer（第 11 次请求）
    SH->>RL: Check(clientIP)
    RL-->>SH: 拒绝（超出限流阈值）
    SH-->>B: 429 Too Many Requests<br/>{retryAfter: int}
```

---

## SEQ-SESSION-3：会话超时与拆除

```mermaid
sequenceDiagram
    participant SR as SessionReaper
    participant SS as SessionStore
    participant NS as NonceStore
    participant CTX as 会话上下文
    participant FP as FramePusher
    participant RR as RTCPReader
    participant DC as DataChannelHandler
    participant WRS as WebRTCServer
    participant B as 浏览器

    Note over SR: 定时器每 5s 触发一次
    SR->>SS: reapExpired()
    activate SR
    SS->>SS: 查找 expiresAt 早于 now 的会话（30s 上限）
    SS->>CTX: context.Cancel(sessionID)
    deactivate SR

    Note over CTX: 取消信号向下传播
    CTX-->>FP: ctx.Done()
    CTX-->>DC: ctx.Done()

    activate FP
    FP->>FP: 退出循环
    FP->>RR: 发送停止信号（关闭通道）
    RR->>RR: 退出 RTCP 读取循环
    deactivate FP

    DC->>B: 关闭 DataChannel
    DC->>DC: 退出循环

    Note over WRS: 所有 goroutine 均已退出
    WRS->>WRS: PeerConnection.Close()
    WRS->>B: DTLS close_notify / ICE 拆除

    SS->>SS: Remove(sessionID)
    NS->>NS: nonce 按 TTL 过期（下次清理时回收）

    Note over WRS: mmap refcount 已释放<br/>（FramePusher 退出前已释放 RLock）

    Note over WRS: 强制终止截止时间 35s<br/>若 t+35s 时仍有 goroutine 存活，<br/>则无条件调用 PeerConnection.Close()
```

---

## 超时配置汇总

| 超时项 | 时长 | 执行组件 | 超时后动作 |
|---|---|---|---|
| ICE 协商 | 5s | `WebRTCServer` ICE 截止上下文 | 调用 `PeerConnection.Close()`；移除会话 |
| DataChannel 打开 | 3s | `DataChannelHandler` 打开等待上下文 | 取消会话上下文；各 goroutine 退出 |
| 最大会话时长 | 30s | `SessionStore` 过期字段；`SessionReaper` 定时器 | 取消上下文 → 执行完整拆除流程 |
| 强制终止截止时间 | 35s | 会话创建时启动的看门狗定时器 | 无条件调用 `PeerConnection.Close()` |
