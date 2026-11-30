# LSDC 架构规范

> **语言：** [English](../architecture.md) | **简体中文**

## 系统上下文

LSDC（Live-Stream Dynamic Challenge，实时流动态挑战）是一种基于 WebRTC 的 CAPTCHA（人机验证）服务，通过要求客户端对请求时生成的实时 H.264 视频流做出响应，从而抵御自动化机器人。由于视频内容通过 3D Perlin 噪声生成并编码了会话专属的时间标记，缺乏实时视频解码能力的机器人无法重放录制结果或预测预期答案。

### 外部参与者与系统

| 参与者 / 系统 | 方向 | 说明 |
|---|---|---|
| 浏览器客户端 | 入站 WebRTC + HTTP | 在宿主网站中完成嵌入式 CAPTCHA 挑战的人类用户 |
| 宿主网站 | 出站 JS 嵌入 | 加载 CAPTCHA 组件，并在验证通过后接收签名通行令牌 |
| 管理员操作员 | 入站 HTTPS + WebSocket | 通过 Web 控制台管理服务的人员 |
| 容器镜像仓库 | 拉取（Pull） | 在部署时提供两个 Docker 镜像 |
| Kubernetes 集群 | 运行时 | 运行生产工作负载；提供 ConfigMap 与 Secret 注入 |
| TURN/STUN 服务器 | WebRTC ICE | 用于 NAT 穿透的外部中继（开发模式下可选） |

---

## 组件清单

### CAPTCHA 组件（15 个）

---

#### Config
- **包路径**：`internal/config`
- **职责**：从环境变量和可选的 YAML 文件加载、校验并暴露所有运行时配置。
- **输入**：环境变量、`lsdc.yaml` 文件路径
- **输出**：供所有其他组件在启动时使用的 `Config` 结构体
- **故障模式**：若 `LSDC_CONSOLE_SECRET` 缺失或长度小于 32 字节，则在启动时触发 panic；若缺少任何必填字段，则返回描述性错误，使进程在对外提供服务前退出。

---

#### NaluPool
- **包路径**：`internal/pool`
- **职责**：对包含 `.h264` + `.idx` 文件的目录执行内存映射（mmap），并支持按帧索引随机读取单个 NAL 单元。
- **输入**：池目录路径、帧索引请求 `(fileID, frameIndex)`
- **输出**：原始 NAL 单元字节切片（从 mmap 区域零拷贝返回）
- **故障模式**：帧索引越界时返回错误；读取时发生 CRC32 校验不匹配会返回错误并跳过该帧；启动时 mmap 失败属于致命错误。

---

#### HotColdPool
- **包路径**：`internal/pool`
- **职责**：管理两个 `NaluPool` 实例（热池与冷池），并执行原子化的热/冷切换，确保进行中的会话永不中断。
- **输入**：来自管理控制台的切换命令、新池目录路径
- **输出**：指向当前热池的 `NaluPool` 引用；切换完成通知
- **故障模式**：如果冷池加载失败，则中止切换并保持热池处于活跃状态；切换操作通过互斥锁串行化，并发切换请求会排队执行，避免状态损坏。

---

#### Renderer
- **包路径**：`internal/render`
- **职责**：针对给定的会话种子（seed）和帧索引，生成 320×240 的 CIELAB 着色 Perlin 噪声像素帧。
- **输入**：会话种子（`uint64`）、帧索引（`uint32`）、噪声参数
- **输出**：原始 YCbCr 像素缓冲区（320×240）
- **故障模式**：Perlin 噪声库错误对当前帧视为致命错误；生产者会丢弃该帧并记录日志。

---

#### Encoder
- **包路径**：`internal/encode`
- **职责**：将 YCbCr 像素缓冲区编码为适用于 WebRTC 的固定档次/级别（Baseline 3.0、320×240、10 FPS）的 H.264 Annex-B NAL 单元。
- **输入**：YCbCr 像素缓冲区、编码参数
- **输出**：H.264 Annex-B 字节切片
- **故障模式**：编码错误返回给调用方；生产者记录日志并跳过该帧。

---

#### Producer (cmd)
- **包路径**：`cmd/producer`
- **职责**：离线 CLI 工具，以流水线方式驱动 Renderer + Encoder 预生成 `.h264` + `.idx` 池文件。渲染 goroutine 向有界通道（32 帧前瞻）填充数据，主 goroutine 并发地将像素流式写入 ffmpeg 的 stdin，从而无论总帧数多少都能将峰值内存占用控制在有界范围内。
- **输入**：CLI 参数：输出目录、种子、帧数
- **输出**：写入输出目录的 `pool.h264` 和 `pool.idx`
- **故障模式**：将错误写入 stderr 并以非零退出码退出。

---

#### SessionStore
- **包路径**：`internal/session`
- **职责**：创建、查询和过期清理 CAPTCHA 会话；在创建时为每个会话打上当前的 `pool_epoch` 标记。
- **输入**：创建会话请求（客户端 IP、User-Agent）；按会话 ID 查询
- **输出**：包含会话 ID、nonce、池纪元（pool epoch）、创建时间戳及过期时间的 `Session` 结构体
- **故障模式**：已过期的会话会以明确的错误码被拒绝；未知会话 ID 返回 `ErrNotFound`；存储容量有界，后台定时器会定期淘汰过期条目。

---

#### NonceStore
- **包路径**：`internal/session`
- **职责**：为会话签发一次性 nonce，并在首次使用后立即失效，以防止重放攻击。
- **输入**：签发 nonce 请求（会话 ID）；消费 nonce 请求（nonce 值）
- **输出**：签发时返回 nonce 字符串；消费时返回已消费/已拒绝的布尔状态
- **故障模式**：消费已使用过的 nonce 会返回 `ErrNonceReplayed`；nonce 的 TTL 与会话过期时间一致，由与 SessionStore 相同的后台定时器清理。

---

#### Validator
- **包路径**：`internal/validate`
- **职责**：针对客户端的挑战响应执行 7 阶段验证流水线，并在通过时返回签名通行令牌。
- **输入**：`ValidationRequest`（会话 ID、nonce、上报的帧索引、时间采样、行为信号）
- **输出**：`ValidationResult`（通过/失败、签名令牌、失败阶段）
- **故障模式**：7 个阶段均可独立失败；首个失败阶段会短路整个流水线，并将失败原因记录到审计日志。

---

#### BehavioralScorer
- **包路径**：`internal/validate`
- **职责**：对客户端行为信号（鼠标移动熵、交互时间方差）进行评分，并输出类人概率分数。
- **输入**：来自数据通道的 `BehavioralSample` 切片
- **输出**：位于 `[0, 1]` 区间的 `float64` 分数；对照配置阈值判定通过/失败
- **故障模式**：格式错误的采样会记录警告并被忽略；若到达的采样数少于最低要求，该阶段以 `ErrInsufficientSamples` 失败。

---

#### WebRTCServer
- **包路径**：`internal/webrtc`
- **职责**：接收传入的 WebRTC offer/answer 信令交换、建立对等连接，并为每个会话协调 FramePusher 和 DataChannelHandler。
- **输入**：来自 SignalingHandler 的 SDP offer；ICE candidates
- **输出**：SDP answer；每个会话已建立的 `PeerConnection`
- **故障模式**：ICE 超时会关闭对等连接并将该会话标记为失败；会话过期时通过 context 取消对等连接的 goroutine。

---

#### SignalingHandler
- **包路径**：`internal/webrtc`
- **职责**：`/signal` 端点的 HTTP 处理器；反序列化 SDP offer 和 ICE candidates 并传递给 WebRTCServer。
- **输入**：包含 SDP 或 ICE candidate 的 JSON 请求体的 HTTP POST
- **输出**：包含 SDP answer 或确认信息的 HTTP 响应
- **故障模式**：JSON 格式错误返回 HTTP 400；会话未找到返回 HTTP 404；内部 WebRTC 错误返回 HTTP 500。

---

#### FramePusher
- **包路径**：`internal/webrtc`
- **职责**：每会话独立的 goroutine，以 10 FPS 的速率从热 `NaluPool` 读取 NAL 单元并写入 WebRTC 视频轨道。
- **输入**：热 `NaluPool` 引用、会话种子、帧调度器（定时器）
- **输出**：对等连接视频轨道上的 RTP 数据包
- **故障模式**：池读取错误会被记录并跳过当前帧；轨道写入错误（例如对端断开连接）会导致 goroutine 退出并发出会话终止信号。

---

#### DataChannelHandler
- **包路径**：`internal/webrtc`
- **职责**：每会话独立的 goroutine，负责管理 WebRTC 数据通道，向客户端发送挑战参数，并接收行为采样和最终挑战响应。
- **输入**：已建立的数据通道；来自 SessionStore 的挑战参数
- **输出**：转发给 Validator 的 `BehavioralSample` 切片；挑战响应事件
- **故障模式**：格式错误的消息会被忽略；通道关闭将触发会话清理。

---

#### HealthHandler
- **包路径**：`internal/health`
- **职责**：为 Kubernetes 探针提供 `/healthz`（存活）和 `/readyz`（就绪）端点。
- **输入**：HTTP GET 请求；内部就绪标志
- **输出**：通过时返回带 JSON 响应体的 HTTP 200；未就绪时返回 HTTP 503
- **故障模式**：永不触发致命错误；始终返回有效的 HTTP 响应。

---

### 控制台组件（6 个）

---

#### AuthHandler
- **包路径**：`internal/console`
- **职责**：处理管理员登录/登出，使用 `LSDC_CONSOLE_SECRET` 签发并验证签名会话 Cookie，并在所有状态变更请求上强制校验 CSRF 令牌。
- **输入**：HTTP 登录表单（用户名 + 密码）；后续请求中的会话 Cookie
- **输出**：成功时返回签名会话 Cookie；在响应头中返回 CSRF 令牌
- **故障模式**：凭据无效返回 HTTP 401；CSRF 不匹配返回 HTTP 403；bcrypt 成本因子始终 ≥ 12。

---

#### ConsoleAPIHandler
- **包路径**：`internal/console`
- **职责**：管理控制台的 REST API：会话列表查询、触发池切换、指标快照、管理员账户管理。
- **输入**：来自 React 前端的已认证 HTTP 请求
- **输出**：JSON 响应
- **故障模式**：未认证请求返回 HTTP 401；无效载荷返回 HTTP 422；每次状态变更调用均会写入一条审计日志。

---

#### WSBroadcaster
- **包路径**：`internal/console`
- **职责**：维护来自管理控制台客户端的活跃 WebSocket 连接注册表，并扇出推送实时指标与事件消息。
- **输入**：来自 MetricsCollector 的指标快照（通过通道）；新的 WebSocket 升级请求
- **输出**：推送至所有已连接客户端的 JSON 帧
- **故障模式**：通过写入错误检测失效连接并将其从注册表中移除；广播器永不因慢客户端阻塞（采用满时丢弃语义的有界通道）。

---

#### AdminStore
- **包路径**：`internal/console`
- **职责**：将管理员账户（用户名、bcrypt 哈希、角色）持久化到 SQLite 数据库；在首次运行时初始化种子管理员账户。
- **输入**：用户创建、更新、删除与查询请求
- **输出**：`AdminUser` 结构体；约束冲突时返回错误
- **故障模式**：数据库错误返回给调用方；若种子用户已存在，则初始化为空操作；写入时强制校验 bcrypt 成本因子。

---

#### AuditLog
- **包路径**：`internal/console`
- **职责**：为每一次管理员操作追加一条结构化审计日志（操作者、动作、目标、时间戳、结果）。
- **输入**：来自 AuthHandler 和 ConsoleAPIHandler 的 `AuditEntry` 结构体
- **输出**：仅追加日志文件（JSON Lines）；用于控制台实时展示的内存环形缓冲区
- **故障模式**：日志写入错误输出到 stderr 但永不向上传播给调用方；环形缓冲区大小有界，溢出时丢弃最旧条目。

---

#### MetricsCollector
- **包路径**：`internal/metrics`
- **职责**：聚合每秒计数器与仪表盘指标（活跃会话数、每秒验证数、通过率、池纪元），并将快照发布至 WSBroadcaster。
- **输入**：来自 SessionStore、Validator、HotColdPool 的递增/仪表盘调用
- **输出**：1 秒定时器通道上的 `MetricsSnapshot` 结构体
- **故障模式**：计数器递增为原子操作且永不阻塞；已停止的采集器会静默丢弃传入的递增调用。

---

## 部署单元

### 二进制文件

| 二进制文件 | 包路径 | 说明 |
|---|---|---|
| `server` | `cmd/server` | 主服务端：WebRTC CAPTCHA 引擎 + 管理控制台，单一 HTTP 监听器 |
| `producer` | `cmd/producer` | 离线池生成器；不在生产容器中运行 |

### Docker 镜像

| 镜像 | 基础镜像 | 内容 | 运行身份 |
|---|---|---|---|
| `lsdc-server` | `gcr.io/distroless/static:nonroot` | `server` 二进制文件 + 池文件 | UID 65534 (nobody) |
| `lsdc-producer` | `gcr.io/distroless/static:nonroot` | `producer` 二进制文件 | UID 65534 (nobody) |

### Kubernetes 资源

| 资源 | 类型（Kind） | 说明 |
|---|---|---|
| `lsdc` | Deployment | 2+ 副本的 `lsdc-server`；基于 CPU 的 HPA |
| `lsdc` | Service | 8099 端口上的 ClusterIP |
| `lsdc` | Ingress | TLS 终止，将路径 `/` 路由至 lsdc Service |
| `lsdc-config` | ConfigMap | 非敏感环境变量：`LSDC_ADDR`、`LSDC_CONFIG`、`LSDC_POOL_PATH`、`LSDC_DATA_PATH` |
| `lsdc-secrets` | Secret | `LSDC_CONSOLE_SECRET`、`LSDC_ADMIN_SEED_USER`、`LSDC_ADMIN_SEED_PASS` |
| `lsdc-pool` | PersistentVolumeClaim | 存放 `.h264`/`.idx` 池文件的 ReadWriteOnce 卷（在服务端以只读方式挂载） |
| `lsdc-data` | PersistentVolumeClaim | 存放 `admins.json` 和 `audit.log` 的 ReadWriteOnce 卷 |

---

## 并发模型

所有 goroutine 均使用派生自根 context 的 `context.Context` 启动，该根 context 在收到 SIGTERM/SIGINT 时取消，以确保优雅停机。

| Goroutine | 数量 | 生命周期 | 取消方式 |
|---|---|---|---|
| HTTP server | 1 | 进程生命周期 | 根 context 取消时调用 `server.Shutdown(ctx)` |
| SessionStore 过期定时器 | 1 | 进程生命周期 | 根 context 取消 |
| NonceStore 过期定时器 | 1（与 SessionStore 共用） | 进程生命周期 | 根 context 取消 |
| MetricsCollector 定时器 | 1 | 进程生命周期 | 根 context 取消 |
| WSBroadcaster 扇出循环 | 1 | 进程生命周期 | 根 context 取消 |
| FramePusher | 每个活跃会话 1 个 | 会话生命周期 | 会话 context 取消 |
| DataChannelHandler | 每个活跃会话 1 个 | 会话生命周期 | 会话 context 取消 |
| WebRTC ICE/DTLS 工作协程 | 每个活跃会话 1 个（由 pion 管理） | 会话生命周期 | `PeerConnection.Close()` |
| HotColdPool 切换工作协程 | 0–1（瞬态） | 切换操作期间 | 完成或出错时返回 |

**使用的同步原语：**

- HotColdPool 中的 `sync.RWMutex`，用于在切换期间保护热池指针
- SessionStore 与 NonceStore 中的 `sync.Map`，用于并发会话访问
- MetricsCollector 中的 `sync/atomic` 计数器
- WSBroadcaster 中的有界缓冲通道（满时丢弃），用于将生产者与慢 WebSocket 客户端解耦

---

## 内存模型

### mmap 区域

池中的每个 `.h264` 文件在启动时由 `NaluPool` 以只读方式内存映射。mmap 区域的生命周期与 `NaluPool` 实例一致。`NaluPool.Read` 返回的 NAL 单元切片是 mmap 区域的子切片——零拷贝、无内存分配。

调用方**严禁**在单次 RTP 写入完成后继续持有返回的切片。切片交给 pion 的轨道写入器后会被复制到 RTP 数据包中，因此 mmap 区域随后可以自由切换释放。

### 热/冷池生命周期

1. **热池**（`NaluPool` H）：在启动时（或首次成功切换后）完成 mmap。所有活跃的 FramePusher 在 `RWMutex.RLock` 保护下通过指针读取引用该池。
2. **冷池**（`NaluPool` C）：由切换工作协程完成 mmap。在切换提交前不会暴露给 FramePusher。
3. **切换提交**：切换工作协程获取 `RWMutex.Lock`，原子地将 H 替换为 C，递增 `pool_epoch`，并释放锁。旧的 H 在锁释放后执行 `munmap`。在切换前已持有 RLock 的任何 FramePusher 会继续使用旧 mmap 直至释放锁（即完成当前帧的写入），之后重新获取 RLock 时即获得新的热池指针。

### 引用计数

未使用显式引用计数。安全性由以下机制保障：
- `RWMutex` 确保释放旧 mmap 时不存在任何读协程持有引用
- 帧切片在释放锁之前已完成消费（复制到 RTP 数据包中）

### 有界内存结构

| 结构 | 上限 | 淘汰策略 |
|---|---|---|
| SessionStore | `LSDC_MAX_SESSIONS`（默认 10 000） | 后台定时器淘汰过期条目 |
| NonceStore | 与 SessionStore 共同受限 | 随父会话一同淘汰 |
| AuditLog 环形缓冲区 | 1 000 条记录 | 溢出时丢弃最旧条目 |
| WSBroadcaster 发送通道 | 每个客户端 256 条消息 | 满时丢弃（慢客户端丢失事件，不影响服务端） |
