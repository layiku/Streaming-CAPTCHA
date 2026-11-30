# LSDC 接口设计文档

> **语言：** [English](../interfaces.md) | **简体中文**

本文档是所有公共接口的权威契约。所有实现均须满足以下定义。

---

## 1. Go 接口 — 按包划分

### `internal/color`

```go
// DeltaL 返回两个 sRGB 颜色之间的 CIELAB L* 差值。
// 两个输入的每个通道均为 8 位（0-255）。
func DeltaL(r1, g1, b1, r2, g2, b2 uint8) float64

// ToLAB 将 sRGB 颜色转换为 CIELAB（L*, a*, b*）。
func ToLAB(r, g, b uint8) (l, a, bStar float64)

// PulseColor 返回处于 [0,1] 区间的 Perlin 噪声脉冲值对应的 sRGB 颜色。
// 采用 CIELAB 线性渐变，确保 DeltaL* 具备感知均匀性。
func PulseColor(pulse float64) (r, g, b uint8)
```

---

### `internal/config`

```go
type Config struct {
    // 网络配置
    Addr string // LSDC_ADDR，默认 "0.0.0.0:8099"

    // 存储配置
    PoolPath   string // LSDC_POOL_PATH，必填
    DataPath   string // LSDC_DATA_PATH；未设置时默认同 PoolPath
    ConfigFile string // LSDC_CONFIG，可选 YAML 路径

    // 运行模式
    Dev bool // LSDC_DEV，仅限 localhost ICE

    // 身份认证
    ConsoleSecret   []byte // LSDC_CONSOLE_SECRET，至少 32 字节，必填
    AdminBcryptCost int    // LSDC_ADMIN_BCRYPT_COST，默认 12，最小 12
    AdminSeedUser   string // LSDC_ADMIN_SEED_USER，可选
    AdminSeedPass   string // LSDC_ADMIN_SEED_PASS，可选

    // 行为评分器信号权重（lsdc.yaml / 支持热重载）
    BehavioralWeightCurvature float64 // behavioral_weight_curvature，默认 0.25
    BehavioralWeightFitts     float64 // behavioral_weight_fitts，    默认 0.35
    BehavioralWeightAccel     float64 // behavioral_weight_accel，    默认 0.25
    BehavioralWeightPause     float64 // behavioral_weight_pause，    默认 0.15

    // 调优参数（lsdc.yaml / 支持热重载）
    MaxSessions       int           // max_sessions，默认 10000
    SessionTTL        time.Duration // session_ttl，默认 30s
    ICETimeoutSec     int           // ice_timeout_sec，默认 5
    DCOpenTimeoutSec  int           // dc_open_timeout_sec，默认 3
    ForceDrainSec     int           // force_drain_sec，默认 35
    PoolSwapIntervalM int           // pool_swap_interval_min，默认 10
    NoiseOctaves      int           // noise_octaves，默认 4，范围 1-8
    NoisePersistence  float64       // noise_persistence，默认 0.5
    ToleranceFrames   int           // tolerance_frames，默认 2，范围 1-5
    BehaviorThreshold float64       // behavior_threshold，默认 0.70
    RateLimitPerMin   int           // rate_limit_per_min，默认 10
    DCMsgRateLimit    int           // dc_msg_rate_limit，默认 10
}

// Load 读取环境变量与可选的 YAML 配置文件。
// 若 ConsoleSecret 缺失或长度小于 32 字节则返回错误。
func Load() (*Config, error)

// HotReload 将部分配置映射中的可更新字段合并到当前配置。
// 不可更新字段（Addr、PoolPath、ConsoleSecret）会被忽略。
func (c *Config) HotReload(fields map[string]any) error

// Snapshot 返回当前配置的副本（可安全用于 JSON 序列化）。
func (c *Config) Snapshot() Config
```

---

### `internal/encoder`

```go
// Encoder 将 YCbCr 像素缓冲区编码为 H.264 Annex-B NAL 单元。
type Encoder interface {
    // Encode 编码单帧，返回 Annex-B 字节切片或错误。
    Encode(frame *image.YCbCr) ([]byte, error)
    // Close 释放编码器资源。
    Close() error
}

// NewEncoder 返回配置为 320x240 @ 10FPS、Baseline 3.0、CBR 的 H.264 编码器。
// CGO_ENABLED=0 — 使用纯 Go 实现的 H.264 库。
func NewEncoder(cfg *config.Config) (Encoder, error)
```

---

### `internal/pool`

```go
// IndexRecord 是每个 .idx 文件中的 24 字节二进制记录。
// 布局（小端序）：
//   [0:8]   ByteOffset     uint64  — NALU 在 .h264 文件中的字节偏移
//   [8:12]  NaluLength     uint32  — NALU 的字节长度
//   [12:16] LuminanceDelta float32 — 脉冲帧的 CIELAB DeltaL*
//   [16:20] CRC32          uint32  — NALU 字节数据的 CRC32
//   [20:24] Reserved       uint32  — 置零（保留供未来使用）
type IndexRecord struct {
    ByteOffset     uint64
    NaluLength     uint32
    LuminanceDelta float32
    CRC32          uint32
    Reserved       uint32
}

// NaluPool 提供对 mmap 映射池中 NAL 单元的零拷贝随机访问。
type NaluPool interface {
    // Read 返回给定帧索引在 mmap 区域中的子切片。
    // 该切片仅在下一次 RLock/RUnlock 周期前有效。
    // 若存储的 CRC32 与计算值不匹配，则返回 ErrCRCMismatch。
    Read(frameIndex uint32) ([]byte, error)
    // FrameCount 返回此池中的总帧数。
    FrameCount() uint32
    // Close 解除内存映射并释放文件句柄。
    Close() error
}

// HotColdPool 管理两个 NaluPool 实例并提供原子切换能力。
type HotColdPool interface {
    // Acquire 在 RLock 保护下返回当前热 NaluPool。
    // 调用方在消费完 NALU 切片后必须调用 Release。
    Acquire() (NaluPool, func())
    // CurrentEpoch 返回当前池纪元（uint64）。
    CurrentEpoch() uint64
    // RequestSwap 将切换至 newPoolPath 的请求入队。
    // 立即返回；切换操作在 swapper goroutine 中异步执行。
    RequestSwap(newPoolPath string) error
    // Close 关闭 swapper goroutine 并释放所有资源。
    Close() error
}

// Load 打开并 mmap 目录 dir 中所有的 .h264/.idx 文件对，校验 idx 的 CRC32。
func Load(dir string) (*NaluPool, error)

// NewHotColdPool 使用已加载的热池进行初始化。
func NewHotColdPool(hot *NaluPool) *HotColdPool

var ErrCRCMismatch = errors.New("pool: CRC32 mismatch")
var ErrFrameOutOfRange = errors.New("pool: frame index out of range")
```

---

### `internal/renderer`

```go
// FrameParams 控制单帧的渲染参数。
type FrameParams struct {
    Seed        uint64
    FrameIndex  uint32
    Octaves     int
    Persistence float64
}

// Renderer 基于 Perlin 噪声生成 YCbCr 像素缓冲区。
type Renderer interface {
    // Render 生成一帧 320x240 的 YCbCr 图像。
    Render(p FrameParams) (*image.YCbCr, error)
}

// NewRenderer 返回使用 3D Perlin 噪声（绝不使用 sin(t)）的 Renderer。
func NewRenderer() Renderer
```

---

### `internal/session`

```go
// Session 保存单个活跃 CAPTCHA 挑战的状态。
type Session struct {
    ID         string        // UUID v4
    PoolEpoch  uint64        // 创建时的池纪元 — 设定后不可变
    Nonce      string        // 32 字节十六进制，一次性使用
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

// SessionStore 管理 CAPTCHA 会话的生命周期。
type SessionStore interface {
    Create(clientIP, userAgent string, poolEpoch uint64) (*Session, context.Context, error)
    Get(id string) (*Session, error)
    List() []*Session
    ForceTerminate(id string) error
    Close() error
}

// NonceStore 签发并消费一次性 nonce。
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
// ValidateRequest 携带 7 阶段验证流水线的全部输入。
// 定义在此处，使 validator 无需导入 internal/session。
type ValidateRequest struct {
    SessionID         string
    PoolEpoch         uint64    // 来自会话创建时的记录
    Nonce             string
    ReportedFrame     uint32    // 客户端上报的帧索引
    ClickX            float32   // 归一化坐标 [0,1]
    ClickY            float32   // 归一化坐标 [0,1]
    TimingSamples     []int64   // 客户端侧时间戳（ms）
    RTT               int64     // RTCP 测量的往返时延（ms）
    BehavioralSamples []BehavioralSample
}

// BehavioralSample 表示来自客户端的单次鼠标/指针事件。
type BehavioralSample struct {
    T         int64   // 距挑战开始的时间偏移（ms）
    X         float32 // 归一化坐标 [0,1]
    Y         float32 // 归一化坐标 [0,1]
    EventType string  // "move" | "click" | "scroll"
}

// ValidateResult 是流水线的返回结果。
type ValidateResult struct {
    Pass        bool
    SignedToken string    // HMAC 签名的 JWT；仅在 Pass 为 true 时非空
    FailStage   int       // 0 = 通过；1-7 = 失败阶段编号
    FailReason  string    // 机器可读原因码
    Escalate    bool      // 第 6 阶段触发二次挑战时为 true
    FraudScore  float64   // BehavioralScorer 输出 [0,1]；越低表示越像人类
}

// Validator 运行 7 阶段验证流水线。
type Validator interface {
    Validate(ctx context.Context, req ValidateRequest) ValidateResult
}

// BehavioralWeights 保存评分器使用的各信号权重。
// 四个权重之和应为 1.0。
type BehavioralWeights struct {
    Curvature float64 // 曲率熵欺诈贡献权重
    Fitts     float64 // 菲茨定律（Fitts's Law）偏差欺诈贡献权重
    Accel     float64 // 加速度方差欺诈贡献权重
    Pause     float64 // 点击后停顿欺诈贡献权重
}

// DefaultWeights 返回经验选定的默认信号权重。
func DefaultWeights() BehavioralWeights

// BehavioralScorer 对行为采样切片进行评分。
type BehavioralScorer interface {
    Score(samples []BehavioralSample) float64
}

// NewBehavioralScorer 返回使用指定权重的评分器。
func NewBehavioralScorer(w BehavioralWeights) BehavioralScorer

// New 返回一个 Validator。m 可为 nil（为 nil 时跳过指标记录）。
func New(cfg *config.Config, pool PoolReader, nonces NonceConsumer, m *metrics.MetricsCollector) Validator
```

---

### `internal/metrics`

```go
// MetricsSnapshot 是某一时间点的指标读数。
type MetricsSnapshot struct {
    ActiveSessions  int64
    TotalSessions   int64
    PassRate        float64       // 验证通过比例 [0, 1]
    FailRate        float64       // 验证失败比例
    EscalateRate    float64       // 触发升级挑战的比例
    FraudScoreP50   float64       // 欺诈分中位数
    FraudScoreP95   float64
    FraudScoreP99   float64
    PoolEpoch       uint64
    PoolAge         time.Duration // 距上次池切换的时间
    Uptime          time.Duration // 距采集器创建以来的运行时间
    Timestamp       int64         // Unix 毫秒时间戳
}

// MetricsCollector 聚合计数器与仪表盘指标。
type MetricsCollector struct { /* ... */ }

func NewCollector() *MetricsCollector
```

---

### `internal/console/auth`

```go
// ConsoleSession 表示一个已认证的管理员会话。
type ConsoleSession struct {
    Token     string
    UserID    string
    Username  string
    Role      string    // "admin" | "superadmin"
    CSRFToken string
    CreatedAt time.Time
    ExpiresAt time.Time
}

// AuthHandler 为控制台认证提供 HTTP 处理器和中间件。
type AuthHandler interface {
    // LoginHandler 处理 POST /console/login。
    LoginHandler() http.HandlerFunc
    // LogoutHandler 处理 POST /console/logout。
    LogoutHandler() http.HandlerFunc
    // Middleware 校验会话 Cookie，并在状态变更请求上校验 CSRF。
    Middleware(next http.Handler) http.Handler
    // RequireRole 返回强制校验最低角色要求的中间件。
    RequireRole(role string) func(http.Handler) http.Handler
}
```

---

### `internal/console/api`

```go
// ConsoleAPIHandler 注册所有 /console/api/* 路由。
type ConsoleAPIHandler interface {
    // RegisterRoutes 将所有路由挂载到 mux 的 /console/api/ 前缀下。
    RegisterRoutes(mux *http.ServeMux, auth AuthHandler)
}
```

---

### `internal/console/ws`

```go
// WSBroadcaster 将消息扇出推送给已连接的管理员 WebSocket 客户端。
type WSBroadcaster interface {
    // ServeWS 处理 GET /console/ws 协议升级请求。
    ServeWS(w http.ResponseWriter, r *http.Request)
    // Broadcast 向所有已连接客户端发送 JSON 消息。
    // 采用满时丢弃语义 — 永不阻塞。
    Broadcast(msg any)
    // Stop 关闭广播器并断开所有连接。
    Stop()
}
```

---

### `internal/console/store`

```go
// AdminUser 表示一个控制台管理员账户。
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

// AdminStore 将管理员账户持久化到 JSON 文件（admins.json）。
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
// AuditEntry 记录单次管理员操作。
type AuditEntry struct {
    Timestamp time.Time
    Actor     string
    Action    string
    Target    string
    Result    string
    RemoteIP  string
    Details   map[string]any
}

// AuditLog 是管理员操作的仅追加日志。
type AuditLog interface {
    Append(entry AuditEntry) error
    // Recent 从内存环形缓冲区返回最多 n 条记录（最新的在前）。
    Recent(n int) []AuditEntry
}
```

---

## 2. CAPTCHA HTTP API

### `POST /offer`

发起一个 CAPTCHA 会话。受限流保护（默认每 IP 每分钟 10 次请求）。

**请求体**（`application/json`）：
```json
{
  "sdp":  "<SDP offer string>",
  "type": "offer"
}
```

**响应 200**（`application/json`）：
```json
{
  "sdp":       "<SDP answer string>",
  "type":      "answer",
  "sessionID": "<uuid>",
  "expiresAt": 1711234567
}
```

**错误响应**：
| 状态码 | 条件 |
|---|---|
| 400 | JSON 格式错误或 SDP 无效 |
| 429 | 超出速率限制；设置 `Retry-After` 响应头 |
| 500 | 内部错误（池不可用等） |

---

### `GET /healthz`

存活探针。只要进程在运行，始终返回 200。

**响应 200**：
```json
{ "status": "ok" }
```

---

### `GET /readyz`

就绪探针。仅在池加载完成且服务端已开始接受连接后返回 200。

**响应 200**：
```json
{ "status": "ready" }
```

**响应 503**：
```json
{ "status": "not ready", "reason": "<description>" }
```

---

## 3. 管理控制台 HTTP API

`/console/api/*` 下的所有端点均需有效的 `lsdc_session` Cookie。
状态变更端点均需携带 `X-CSRF-Token` 请求头。

### `POST /console/login`

**请求**（`application/json`）：
```json
{ "username": "admin", "password": "s3cr3t" }
```

**响应 303**：重定向至 `/console/dashboard`；设置 `lsdc_session` Cookie 和 `X-CSRF-Token` 响应头。

**响应 401**：凭据无效或账户已锁定。

---

### `POST /console/logout`

**响应 303**：重定向至 `/console/login`；清除 `lsdc_session` Cookie。

---

### `GET /console/ws`

WebSocket 升级端点。参见“WebSocket 消息类型”章节。

---

### `GET /console/api/dashboard`

**响应 200**：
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

**响应 200**：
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

**响应 200**：单个 `SessionSnapshot` 对象（字段同上）。

**响应 404**：会话不存在。

---

### `POST /console/api/sessions/{id}/terminate`

**响应 200**：
```json
{ "terminated": true }
```

**响应 404**：会话不存在。

---

### `GET /console/api/pool`

**响应 200**（`PoolStatus`）：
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

**请求**：
```json
{ "newPoolPath": "/data/pool/v3" }
```

**响应 202**：
```json
{ "message": "swap enqueued", "currentEpoch": 7 }
```

**响应 409**：已有池切换正在进行中。

---

### `GET /console/api/config`

**响应 200**：当前 `Config` 快照（省略敏感字段）。

---

### `PUT /console/api/config`

**请求**：仅包含可更新字段的部分配置对象。

**响应 200**：更新后的配置快照。

**响应 422**：校验错误及具体字段详情。

---

### `GET /console/api/audit-log`

**查询参数**：`?limit=50&offset=0`

**响应 200**：
```json
{
  "entries": [ { "timestamp": "...", "actor": "...", "action": "...", "target": "...", "result": "...", "remoteIP": "..." } ],
  "total": 1234
}
```

---

### `GET /console/api/admins`

**响应 200**：
```json
{
  "admins": [
    { "id": "...", "username": "...", "role": "admin", "createdAt": "...", "locked": false }
  ]
}
```

---

### `POST /console/api/admins`

需要 `superadmin` 角色。

**请求**：
```json
{ "username": "newadmin", "password": "hunter2hunter2", "role": "admin" }
```

**响应 201**：已创建的 `AdminUser`（不含 bcrypt 哈希）。

---

### `PUT /console/api/admins/{id}/disable`

需要 `superadmin` 角色。将账户设为停用状态。

**响应 200**：`{ "disabled": true }`

---

### `PUT /console/api/admins/{id}/reset-password`

需要 `superadmin` 角色。

**请求**：
```json
{ "newPassword": "newpassword123" }
```

**响应 200**：`{ "updated": true }`

---

## 4. WebSocket 消息类型

所有消息格式：`{ "type": "<type>", "data": { ... } }`

| 类型 | 方向 | 数据字段 |
|---|---|---|
| `metrics` | 服务端→客户端 | `activeSessions int64`、`totalSessions int64`、`passRate float64`、`failRate float64`、`escalateRate float64`、`fraudScoreP50/P95/P99 float64`、`poolEpoch uint64`、`poolAge duration`、`uptime duration`、`timestamp int64` |
| `session_terminated` | 服务端→客户端 | `sessionID string`、`actor string`、`timestamp int64` |
| `pool_swapped` | 服务端→客户端 | `newEpoch uint64`、`path string`、`timestamp int64` |
| `config_changed` | 服务端→客户端 | `diff map[string]any`、`actor string`、`timestamp int64` |
| `admin_event` | 服务端→客户端 | `action string`、`target string`、`actor string`、`timestamp int64` |

---

## 5. DataChannel 线格式

所有消息均为通过名为 `"captcha"` 的 WebRTC 数据通道发送的 UTF-8 JSON。

### `SessionMeta`（服务端 → 浏览器，通道打开时发送）
```json
{
  "type":        "challenge",
  "sessionID":   "<uuid>",
  "nonce":       "<32-byte hex>",
  "targetFrame": 47,
  "poolEpoch":   7
}
```

### `VerifyMessage`（浏览器 → 服务端）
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

### `VerifyResult`（服务端 → 浏览器）
```json
{
  "type":    "result",
  "pass":    true,
  "token":   "<HMAC-signed JWT>",
  "reason":  "",
  "escalate": false
}
```

失败时：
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

## 6. 二进制格式

### `.h264` 池文件

由连续拼接的 H.264 Annex-B NAL 单元组成的扁平字节流，不含任何额外封装。每个 NALU 以 4 字节起始码 `\x00\x00\x00\x01` 开头。配对的 `.idx` 文件提供用于随机访问的字节偏移量。

### `.idx` 索引文件 — `IndexRecord`（24 字节，小端序）

```
偏移    大小  类型     字段            说明
------  ----  -------  --------------  ------------------------------------------
0       8     uint64   ByteOffset      NALU 在配对 .h264 文件中的字节偏移量
8       4     uint32   NaluLength      NALU 的字节长度（不含起始码）
12      4     float32  LuminanceDelta  Perlin 脉冲的 CIELAB DeltaL*（带符号）
16      4     uint32   CRC32           NALU 字节数据的 CRC32（IEEE 多项式）
20      4     uint32   Reserved        置零 — 保留供未来使用
```

单条记录总大小：**24 字节**。第 N 帧在 `.idx` 文件中的字节偏移量为 `N * 24`。

---

## 7. 配置模式 — `lsdc.yaml`

```yaml
# 最大并发 CAPTCHA 会话数。
# 类型：int，默认：10000，范围：[1, 1000000]
max_sessions: 10000

# 单个 CAPTCHA 会话强制过期前的持续时间。
# 类型：duration 字符串，默认："30s"，范围：["10s", "120s"]
session_ttl: "30s"

# 关闭对等连接前的 ICE 协商超时时间。
# 类型：int（秒），默认：5，范围：[1, 30]
ice_timeout_sec: 5

# 数据通道打开超时时间。
# 类型：int（秒），默认：3，范围：[1, 10]
dc_open_timeout_sec: 3

# 池切换时强制关闭旧会话前的排空超时时间。
# 类型：int（秒），默认：35，范围：[10, 120]
force_drain_sec: 35

# 定时池切换间隔。
# 类型：int（分钟），默认：10，范围：[1, 1440]
pool_swap_interval_min: 10

# 帧渲染使用的 Perlin 噪声倍频（octave）数量。
# 类型：int，默认：4，范围：[1, 8]
noise_octaves: 4

# Perlin 噪声持续度（每个倍频的振幅衰减系数）。
# 类型：float，默认：0.5，范围：[0.1, 0.9]
noise_persistence: 0.5

# 时间校验的帧容差窗口（±N 帧）。
# 类型：int，默认：2，范围：[1, 5]
tolerance_frames: 2

# BehavioralScorer 通过阈值。高于该值的分数将触发升级挑战。
# 类型：float，默认：0.70，范围：[0.50, 0.99]
behavior_threshold: 0.70

# 单 IP 对 /offer 请求的速率限制（每分钟）。
# 类型：int，默认：10，范围：[1, 1000]
rate_limit_per_min: 10

# 单会话的 DataChannel 消息速率限制。
# 类型：int，默认：10，范围：[1, 1000]
dc_msg_rate_limit: 10

# 行为评分器信号权重（之和必须为 1.0）。
# 可通过 `go run ./cmd/calibrate --optimize` 基于标注语料库调优。
behavioral_weight_curvature: 0.25
behavioral_weight_fitts:     0.35
behavioral_weight_accel:     0.25
behavioral_weight_pause:     0.15
```

---

## 8. 管理端数据模型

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

## 9. ValidateRequest 结构体

`ValidateRequest` 是传入 Validator 流水线的唯一结构体。它携带了验证器所需的全部数据，从而使 `internal/validate` 无需导入 `internal/session`（避免循环依赖）。

```go
type ValidateRequest struct {
    // 会话标识
    SessionID  string
    PoolEpoch  uint64  // 在会话创建时打标 — 不可变

    // 第 1 阶段：nonce
    Nonce string

    // 第 3 + 4 阶段：时间校验
    ReportedFrame uint32
    RTT           int64  // RTCP 往返时延（ms）— 绝不使用固定常量

    // 第 5 阶段：空间校验
    ClickX float32  // 相对于视频宽度的归一化坐标 [0,1]
    ClickY float32  // 相对于视频高度的归一化坐标 [0,1]

    // 第 6 阶段：行为校验
    TimingSamples     []int64
    BehavioralSamples []BehavioralSample
}
```

调用方（`DataChannelHandler`）先从 `SessionStore` 解析出会话，提取 `PoolEpoch` 及其他会话字段，再构造 `ValidateRequest` 并调用 `Validator.Validate`。验证器仅接收纯值对象，不持有任何存储引用。
