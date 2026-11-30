> **语言：** [English](../../diagrams/interaction.md) | **简体中文**

# LSDC 交互图

---

## ID-1：CAPTCHA 运行时交互

展示 CAPTCHA 各组件之间的全部运行时调用。标签标明了调用机制：函数调用、goroutine 启动、channel 发送或 WebRTC 轨道写入。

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
    FP[[FramePusher\n每会话 goroutine]]
    DCH[[DataChannelHandler\n每会话 goroutine]]
    VAL(Validator)
    BS(BehavioralScorer)
    MC[(MetricsCollector)]
    HH(HealthHandler)
    BR>浏览器 / 客户端]

    BR -->|HTTP POST /offer SDP| SH
    SH -->|fn: CreateSession| SS
    SS -->|fn: IssueNonce| NS
    SS -->|fn: Increment| MC
    SH -->|fn: CreatePeerConnection| WRS
    WRS -.->|启动 goroutine| FP
    WRS -.->|启动 goroutine| DCH
    WRS -->|SDP answer| BR

    FP ==>|fn: RLock + Read NALU| HC
    FP ==>|WebRTC 轨道写入| BR
    FP -->|fn: Increment| MC

    DCH -->|WebRTC DataChannel 写入\n挑战参数| BR
    BR -->|WebRTC DataChannel\n行为采样| DCH
    BR -->|WebRTC DataChannel\n挑战响应| DCH
    DCH -->|fn: Validate| VAL
    VAL -->|fn: Score| BS
    VAL -->|fn: ConsumeNonce| NS
    VAL -->|fn: Increment| MC
    DCH ==>|WebRTC DataChannel 写入\n通行令牌| BR

    subgraph swapper["swapper goroutine（0-1 个，瞬态）"]
        SW[[HotColdPool.BeginSwap]]
    end
    SW ==>|fn: Lock + 交换指针| HC
    HC -->|fn: Increment pool_epoch| MC

    subgraph sessionReaper["SessionReaper goroutine（1 个，进程生命周期）"]
        SR[[SessionStore.reapExpired]]
    end
    SR -->|fn: 删除过期会话| SS
    SR -->|fn: 删除过期 nonce| NS

    subgraph rtcpReader["RTCPReader goroutine（每会话 1 个，由 pion 管理）"]
        RR[[pion RTCP reader]]
    end
    RR ==>|RTCP 反馈| FP

    HH -->|fn: ReadReady 标志| WRS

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

## ID-2：控制台运行时交互

展示管理控制台各组件之间的全部运行时调用，包括 `WSBroadcaster` 向 N 个已连接管理员浏览器客户端的 WebSocket 扇出推送。

```mermaid
graph TD
    classDef client  fill:#FFF8E1,stroke:#F9A825,color:#000
    classDef handler fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef monitor fill:#FBE9E7,stroke:#BF360C,color:#000

    ABR>管理员浏览器]
    AH(AuthHandler)
    AS[(AdminStore)]
    CA(ConsoleAPIHandler)
    AL[(AuditLog)]
    WS[[WSBroadcaster\n每进程 goroutine]]
    MC[(MetricsCollector)]

    ABR -->|HTTPS POST /console/login| AH
    AH -->|fn: LookupUser| AS
    AH -->|fn: CompareHashAndPassword bcrypt| AS
    AH -->|fn: 追加登录事件| AL
    AH ==>|签名 Cookie + CSRF 令牌| ABR

    ABR -->|HTTPS + Cookie + CSRF| CA
    CA -->|fn: ValidateCookie + CSRF| AH
    CA -->|fn: 追加审计记录| AL
    CA -->|fn: LookupUser / CreateUser / UpdateUser / DeleteUser| AS

    MC -.->|channel: MetricsSnapshot 1s 定时器| WS

    ABR -->|WebSocket 升级 GET /console/ws| WS
    WS -->|fn: 注册客户端连接| WS
    WS ==>|JSON 帧扇出\nWebSocket 写入 × N| ABR

    class ABR client
    class AH,CA handler
    class AS storage
    class AL,MC,WS monitor
```

---

## ID-3：跨子系统交互

控制台组件对 CAPTCHA 内部状态默认是**只读**的。唯一允许跨边界执行的写操作是帧池切换命令和强制终止会话操作，两者均需经过管理员鉴权并记入审计日志。

```mermaid
%% subgraph id["Title"] requires Mermaid v8.14+ for style directives
graph TD
    classDef handler fill:#E3F2FD,stroke:#1565C0,color:#000
    classDef storage fill:#E8F5E9,stroke:#2E7D32,color:#000
    classDef stream  fill:#E0F7FA,stroke:#00838F,color:#000
    classDef monitor fill:#FBE9E7,stroke:#BF360C,color:#000

    subgraph consoleSub["控制台子系统"]
        CA(ConsoleAPIHandler)
        WS[[WSBroadcaster]]
    end

    subgraph captchaSub["CAPTCHA 子系统"]
        SS[(SessionStore)]
        NS[(NonceStore)]
        HC[(HotColdPool)]
        MC[(MetricsCollector)]
    end

    MC -.->|channel: MetricsSnapshot| WS

    CA -->|fn: ListSessions 只读| SS
    CA -->|fn: GetStats 只读| MC
    CA ==>|fn: ForceTerminate 写操作 — 仅管理员| SS

    CA ==>|fn: BeginSwap 写操作 — 仅管理员| HC

    style consoleSub fill:#BBDEFB,stroke:#1565C0,stroke-width:2px
    style captchaSub fill:#B2EBF2,stroke:#00838F,stroke-width:2px

    class CA handler
    class SS,NS storage
    class HC stream
    class MC,WS monitor
```

`MetricsCollector` 被动观察 CAPTCHA 状态：
- `SessionStore` 在状态变更时调用 `MC.Increment("sessions.created")` 和 `MC.Decrement("sessions.active")`。
- `HotColdPool` 在每次切换后调用 `MC.Set("pool.epoch", epoch)`。
- `Validator` 在每次流水线运行后调用 `MC.Increment("validations.pass")` 或 `MC.Increment("validations.fail")`。
- `FramePusher` 每发送一帧调用 `MC.Increment("frames.sent")`。

`MetricsCollector` 从不直接读取 `SessionStore`、`HotColdPool` 或 `NonceStore`；它纯粹是一个事件汇聚点。

---

## 跨组件不变量

### INV-1：`Session.PoolEpoch` 在创建后不可变

`Session.PoolEpoch` 在 `SessionStore.Create` 内部通过持有帧池读锁调用 `HotColdPool.CurrentEpoch()` 一次性原子设置。会话结构体写入存储后永不修改。任何读取 `Session.PoolEpoch` 的代码看到的都是会话创建时活跃的 epoch 值。

### INV-2：Nonce 至多被消费一次

`NonceStore.Consume(nonce)` 是**唯一**将 nonce 标记为已使用的写入方。它执行比较并交换（CAS）操作：nonce 从 `issued` 状态转换到 `consumed` 状态且仅转换一次。后续调用会返回 `ErrNonceReplayed`。其他组件均不得修改 nonce 状态。

### INV-3：仅 `swapper` goroutine 可调用 `HotColdPool.BeginSwap`

切换操作会获取排他写锁。为避免死锁和 epoch 损坏，仅有唯一的 goroutine——即由 `ConsoleAPIHandler` 响应管理员切换命令时瞬态启动的 `swapper`——可以调用 `HotColdPool.BeginSwap`。并发切换请求在 `HotColdPool` 内由互斥锁串行化；第二个请求会等待第一个完成。

### INV-4：控制台 API 对 CAPTCHA 会话状态只读

除明确受特权保护的 `ForceTerminate` 操作（需要管理员角色且记入审计日志）外，`ConsoleAPIHandler` 仅可对 `SessionStore` 执行读操作（`ListSessions`、`GetSession`）。控制台处理程序从不创建会话、签发 nonce，也不与 `NonceStore` 交互。

### INV-5：`AuditLog` 仅支持追加

`AuditLog` 仅暴露 `Append(entry AuditEntry) error` 方法，不提供 `Update`、`Delete` 或 `Truncate` 操作。底层存储（JSON Lines 文件）以 `O_APPEND` 标志打开。用于控制台实时展示的内存环形缓冲区由同一追加路径写入，在 API 侧保持只读。

---

## 错误传播

| 组件 | 错误来源 | 传播路径 | 结果 |
|---|---|---|---|
| `Config` | 环境变量缺失/无效 | `config.Load()` 返回错误 → `main()` 记录日志并调用 `os.Exit(1)` | 进程无法启动 |
| `NaluPool` | 读取时 CRC32 不匹配 | 返回 `ErrCRCMismatch` → `FramePusher` 记录日志、跳过该帧并继续 | 丢弃单帧 |
| `NaluPool` | 打开时 mmap 失败 | 返回错误 → `HotColdPool` 中止切换、记录日志，热池保持不变 | 切换失败；热池完好 |
| `HotColdPool` | 冷池加载失败 | 返回错误 → `ConsoleAPIHandler` 返回 HTTP 500；`AuditLog` 记录失败 | 切换被拒；客户端看到错误 |
| `FramePusher` | 轨道写入失败（对端已断开） | 返回错误 → goroutine 退出并取消会话上下文 | 会话被拆除 |
| `DataChannelHandler` | 客户端发来格式错误的 JSON | 记录警告、忽略消息、等待下一条 | 不影响会话 |
| `DataChannelHandler` | 客户端关闭通道 | goroutine 退出并取消会话上下文 | 会话被拆除 |
| `Validator`（任意阶段） | 阶段校验失败 | 返回 `ValidationResult{Pass: false, FailStage: N}` → `DataChannelHandler` 发送失败令牌 | 客户端挑战失败 |
| `NonceStore` | `ErrNonceReplayed` | 返回给 `Validator` → `Validator` 在阶段 2（nonce 检查）失败 | 挑战失败；拦截重放 |
| `SessionStore` | 会话过期 | 返回 `ErrSessionExpired` → 调用方返回 HTTP 404 或关闭 WebRTC 连接 | 请求被拒绝 |
| `AuthHandler` | bcrypt 密码不匹配 | 返回 HTTP 401；`AuditLog` 记录登录失败尝试 | 登录被拒绝 |
| `AdminStore` | 数据库写入错误 | 返回错误 → `ConsoleAPIHandler` 返回 HTTP 500；`AuditLog` 记录失败 | 管理操作安全失败 |
| `AuditLog` | 文件写入错误 | 输出日志到 stderr；**不向调用方传播** | 丢失单条审计记录；服务继续运行 |
| `WSBroadcaster` | WebSocket 写入错误（慢客户端） | 从注册表中移除客户端并关闭连接 | 该客户端断开；其他客户端不受影响 |
| `HealthHandler` | 任意内部检查失败 | 将就绪标志设为 false → `/readyz` 返回 503 | k8s 停止向该 Pod 路由流量 |
