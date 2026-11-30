> **语言：** [English](../../diagrams/dataflow.md) | **简体中文**

# LSDC 数据流图

---

## DFD-1：离线生产流水线

```mermaid
graph TD
    classDef client  fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef stream  fill:#E0F7FA,stroke:#00838F,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000

    A>FrameParams\nseed · frameIdx · noiseParams] --> B(Renderer)
    B --> C[image.RGBA\n320×240 像素缓冲区]
    C --> D(Encoder)
    D ==> E["[]byte — H.264 Annex-B NALU"]
    E --> F(PoolWriter)
    F --> G[".h264 文件\n(PVC)"]
    F --> H[".idx 文件\n(PVC)"]

    class A client
    class B,C,D,E,F stream
    class G,H storage
```

离线 `producer` 二进制程序遍历种子列表和帧数，对每一帧依次调用 `Renderer` 和 `Encoder`，随后将结果写入磁盘。该过程不产生任何网络 I/O；输出文件随后通过 PersistentVolumeClaim 挂载到服务端容器中。

---

## DFD-2：在线 CAPTCHA 流水线

```mermaid
graph TD
    classDef client   fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef handler  fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage  fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef stream   fill:#E0F7FA,stroke:#00838F,color:#000
    classDef security fill:#F3E5F5,stroke:#6A1B9A,color:#000

    A>浏览器] -->|HTTP POST /offer\nSDP offer JSON| B(SignalingHandler)
    B -->|CreateSession 请求| C[(SessionStore)]
    C -->|Session\nsessionID · nonce · poolEpoch| B
    B -->|SDP offer + 会话上下文| D(WebRTCServer)
    D -->|SDP answer JSON| A
    D -.->|启动 goroutine| E[[FramePusher]]
    D -.->|启动 goroutine| F[[DataChannelHandler]]
    E -->|NaluPool.Read\nfileID · frameIndex| G[(HotColdPool)]
    G ==>|"[]byte NALU (mmap 切片)"| E
    E ==>|RTP 数据包| A
    F -->|挑战参数 JSON| A
    A -->|行为采样 JSON\n经 DataChannel| F
    A -->|挑战响应 JSON\n经 DataChannel| F
    F -->|ValidationRequest| H(Validator)
    H -->|IssueNonce / ConsumeNonce| I[(NonceStore)]
    H -->|ValidationResult| F
    F ==>|签名通行令牌 JSON| A

    class A client
    class B,D handler
    class C,I storage
    class E,F,G stream
    class H security
```

在线流水线由每个会话的两个并发 goroutine（`FramePusher` 和 `DataChannelHandler`）协同驱动。`FramePusher` 从 mmap 映射的帧池以 10 FPS 驱动视频轨道。`DataChannelHandler` 处理所有控制消息。当最终响应到达时，`Validator` 在 `DataChannelHandler` goroutine 内同步执行。

---

## DFD-3：帧池生命周期

```mermaid
%% subgraph id["Title"] requires Mermaid v8.14+ for style directives
graph TD
    classDef client  fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef stream  fill:#E0F7FA,stroke:#00838F,color:#000
    classDef infra   fill:#ECEFF1,stroke:#546E7A,color:#000

    subgraph hotPool["热池（活跃）"]
        HP[(NaluPool H\nmmap 区域 H)]
    end
    subgraph coldPool["冷池（后台）"]
        CP[(NaluPool C\nmmap 区域 C)]
    end
    subgraph framePushers["FramePushers（N 个 goroutine）"]
        FP1[[FramePusher 1]]
        FP2[[FramePusher 2]]
        FPN[[FramePusher N]]
    end

    FP1 ==>|RWMutex.RLock → 读取 NALU| HP
    FP2 ==>|RWMutex.RLock → 读取 NALU| HP
    FPN ==>|RWMutex.RLock → 读取 NALU| HP

    ADM>管理员\n帧池切换命令] -->|加载新帧池目录| CP
    CP ==>|RWMutex.Lock\n原子指针交换\n+pool_epoch++| HP
    HP -.->|munmap 旧区域| OLD[已释放的 mmap]

    style hotPool     fill:#B2EBF2,stroke:#00838F,stroke-width:2px
    style coldPool    fill:#CFD8DC,stroke:#546E7A,stroke-width:2px
    style framePushers fill:#BBDEFB,stroke:#1565C0,stroke-width:2px

    class ADM client
    class HP,FP1,FP2,FPN stream
    class CP,OLD infra
```

切换过程是原子的：排他写锁仅在指针替换期间持有。在加写锁前已进入的读取方不受影响；它们完成当前帧读取后释放读锁，并在下一次加锁时自动切到新的热池。

---

## DFD-4：管理控制台数据流

```mermaid
graph TD
    classDef client  fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef handler fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef stream  fill:#E0F7FA,stroke:#00838F,color:#000
    classDef monitor fill:#FBE9E7,stroke:#BF360C,color:#000

    AB>管理员浏览器] -->|HTTPS POST /console/login\nusername · password| AH(AuthHandler)
    AH -->|bcrypt 校验| AS[(AdminStore)]
    AS -->|AdminUser| AH
    AH ==>|签名会话 Cookie\nCSRF 令牌| AB

    AB -->|HTTPS + 会话 Cookie\n请求头携带 CSRF 令牌| CA(ConsoleAPIHandler)
    CA -->|审计记录| AL[(AuditLog)]
    CA <-->|会话列表 / 统计| SS[(SessionStore)]
    CA -->|切换命令| HC[(HotColdPool)]
    CA <-->|用户增删改查| AS
    CA -->|指标快照请求| MC[(MetricsCollector)]

    MC -.->|MetricsSnapshot\n每秒定时器| WS[[WSBroadcaster]]
    WS ==>|JSON 帧\nWebSocket| AB

    class AB client
    class AH,CA handler
    class AS,SS storage
    class HC stream
    class AL,MC,WS monitor
```

管理控制台采用基于 Cookie 的会话机制（使用 `LSDC_CONSOLE_SECRET` 进行 HMAC-SHA256 签名）以及 CSRF 双重提交令牌。每个会修改状态的 API 调用都会在发送响应前记入 `AuditLog`。WebSocket 连接独立于 REST API 调用，持续推送实时指标。

---

## 数据结构定义

### DFD-1 数据流箭头

| 箭头 | Go 类型 / 传输格式 | 字段说明 |
|---|---|---|
| FrameParams | `render.FrameParams` 结构体 | `Seed uint64`、`FrameIndex uint32`、`NoiseOctaves int`、`NoisePersistence float64` |
| image.RGBA | `*image.NRGBA` | 320×240，每像素 4 字节（R,G,B,A），颜色源自 CIELAB 空间 |
| `[]byte` NALU | `[]byte` | H.264 Annex-B：4 字节起始码 `\x00\x00\x00\x01` + NAL 单元 |
| `.h264` 二进制布局 | 扁平字节流 | 连续拼接的 Annex-B NALU，无额外封装帧头 |
| `.idx` 二进制记录 | 20 字节/帧 | `FrameIndex uint32` · `Offset uint64` · `Length uint32` · `CRC32 uint32` |

### DFD-2 数据流箭头

| 箭头 | Go 类型 / 传输格式 | 字段说明 |
|---|---|---|
| HTTP POST /offer 请求体 | JSON | `{"sdp": "<SDP string>", "type": "offer"}` |
| CreateSession 请求 | `session.CreateRequest` 结构体 | `ClientIP string`、`UserAgent string` |
| Session | `session.Session` 结构体 | `ID string (UUID)`、`Nonce string`、`PoolEpoch uint64`、`CreatedAt time.Time`、`ExpiresAt time.Time` |
| SDP answer | JSON | `{"sdp": "<SDP string>", "type": "answer"}` |
| NaluPool.Read 请求 | `pool.ReadRequest` 结构体 | `FileID uint32`、`FrameIndex uint32` |
| NALU 字节切片 | `[]byte` | mmap 区域的子切片（零拷贝） |
| RTP 数据包 | pion `rtp.Packet` | SSRC、序列号、时间戳（90 kHz 时钟）、H.264 载荷 |
| 挑战参数 | 经 DataChannel 的 JSON | `{"sessionID": "...", "nonce": "...", "targetFrame": uint32, "poolEpoch": uint64}` |
| 行为采样 | 经 DataChannel 的 JSON | `[{"t": int64, "x": float32, "y": float32, "eventType": string}]` |
| 挑战响应 | 经 DataChannel 的 JSON | `{"nonce": "...", "reportedFrame": uint32, "timingSamples": [int64]}` |
| ValidationRequest | `validate.ValidationRequest` 结构体 | `SessionID string`、`Nonce string`、`ReportedFrame uint32`、`TimingSamples []int64`、`BehavioralSamples []BehavioralSample` |
| IssueNonce / ConsumeNonce | 内部存储调用 | 键：`sessionID`，值：nonce 字符串 + 过期时间 |
| ValidationResult | `validate.ValidationResult` 结构体 | `Pass bool`、`SignedToken string`、`FailStage int`、`FailReason string` |
| 签名通行令牌 | 经 DataChannel 的 JSON | `{"token": "<HMAC-signed JWT>", "expiresAt": int64}` |

### DFD-3 数据流箭头

| 箭头 | 说明 |
|---|---|
| RWMutex.RLock → 读取 NALU | 允许多个并发读取方；返回 mmap 的 `[]byte` 子切片 |
| 加载新帧池目录 | 打开文件系统并 mmap 映射目录中的所有 `.h264`/`.idx` 文件 |
| 原子指针交换 | 在排他锁下执行单次指针写入；递增 `pool_epoch uint64` |
| munmap 旧区域 | 在释放锁后对旧 mmap 切片调用 `syscall.Munmap` |

### DFD-4 数据流箭头

| 箭头 | Go 类型 / 传输格式 | 字段说明 |
|---|---|---|
| POST /console/login | JSON | `{"username": "...", "password": "..."}` |
| 签名会话 Cookie | HTTP Set-Cookie | HMAC-SHA256 签名，`HttpOnly; Secure; SameSite=Strict` |
| CSRF 令牌 | HTTP 响应头 `X-CSRF-Token` | 随机 32 字节十六进制字符串，存储于会话中 |
| ConsoleAPI 请求 | JSON（随端点而异） | 通过 Cookie 鉴权；在 `X-CSRF-Token` 请求头中携带 CSRF 令牌 |
| AuditEntry | `console.AuditEntry` 结构体 | `Timestamp time.Time`、`Actor string`、`Action string`、`Target string`、`Result string`、`RemoteIP string` |
| 会话列表 | JSON 数组 | `[{"id": "...", "clientIP": "...", "createdAt": int64, "poolEpoch": uint64, "state": string}]` |
| 切换命令 | `pool.SwapRequest` 结构体 | `NewPoolPath string` |
| MetricsSnapshot | `metrics.Snapshot` 结构体 | `ActiveSessions int`、`ValidationsPerSec float64`、`PassRate float64`、`PoolEpoch uint64`、`Timestamp int64` |
| WebSocket JSON 帧 | JSON | 字段与 `MetricsSnapshot` 一致，外层信封：`{"type": "metrics", "data": {...}}` |
