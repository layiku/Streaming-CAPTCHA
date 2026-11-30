# LSDC 管理控制台参考手册

> **语言：** [English](../console.md) | **简体中文**

## 概述

LSDC 管理控制台是内嵌于主 `lsdc` 二进制文件中的 Web 运维界面。它与 CAPTCHA 引擎共用同一个 HTTP 监听器（默认 `0.0.0.0:8099`），并通过 `/console/` 路径前缀对外提供服务。

**架构**：Go 后端处理器（`internal/console/*`）通过内嵌的 `embed.FS` 提供预构建的 React + TypeScript SPA，无需独立的服务进程或反向代理。前端通过 REST API 调用和持久 WebSocket 连接与后端通信。

**访问控制**：控制台仅供人类操作员使用，采用基于 Cookie 的身份认证，并对所有状态变更请求强制执行 CSRF 校验。`/console/` 路径下不提供任何面向公众的 CAPTCHA 客户端 API。

---

## 身份认证

### 会话 Cookie

登录成功后，服务端签发带有签名的会话 Cookie：

```
Set-Cookie: lsdc_session=<token>; HttpOnly; Secure; SameSite=Strict; Max-Age=1800
```

- **令牌（Token）**：32 字节随机数，采用 base64url 编码
- **签名**：使用 `LSDC_CONSOLE_SECRET`（至少 32 字节）作为密钥的 HMAC-SHA256
- **有效期**：自最后一次活动起 30 分钟；每次已认证请求都会续期
- **标志**：`HttpOnly`（禁止 JS 访问）、`Secure`（仅限 HTTPS）、`SameSite=Strict`（禁止跨站发送）

### CSRF 双重提交校验

所有状态变更请求（POST、PUT、DELETE、PATCH）均需携带 CSRF 令牌：

1. 登录时，服务端生成随机 32 字节十六进制 CSRF 令牌，并通过 `X-CSRF-Token` 响应头返回。
2. 前端将该令牌保存在内存中（不存入 Cookie 或 localStorage），并在每次状态变更调用中通过 `X-CSRF-Token` 请求头发送。
3. 服务端校验请求头中的令牌是否与控制台会话中存储的值一致。
4. 缺少该请求头或令牌不匹配的请求将收到 HTTP 403。

### bcrypt 密码哈希

所有管理员密码均以 bcrypt 哈希形式存储。成本因子通过 `LSDC_ADMIN_BCRYPT_COST` 配置（默认 12，最小 12）。密码绝不以明文或可逆加密形式存储。

### 账户锁定策略

| 条件 | 动作 |
|---|---|
| 连续 5 次登录失败 | 账户锁定 15 分钟 |
| 锁定期间尝试登录 | 立即拒绝；返回 `retryAfter` |
| 登录成功 | 重置失败计数器 |

每一次失败尝试和每一次锁定事件都会写入审计日志。

### 会话过期与登出

- 会话在无活动 30 分钟后过期。
- 通过 `POST /console/logout` 显式登出会立即使会话失效。
- 会话过期或登出时会清除会话 Cookie（`Max-Age=0`）。

---

## 权限控制

系统存在两种角色：

| 角色 | 权限能力 |
|---|---|
| `admin` | 所有只读操作；强制终止会话；触发池切换；编辑配置 |
| `superadmin` | 具备 `admin` 的全部能力 + 创建/更新/删除管理员账户 |

角色与 bcrypt 哈希一同保存在 `AdminStore` 中。首次运行时创建的初始种子账户（`LSDC_ADMIN_SEED_USER` / `LSDC_ADMIN_SEED_PASS`）的角色为 `superadmin`。

`/console/api/` 下的所有路由均要求有效的会话 Cookie。创建、修改或删除管理员账户的路由额外要求 `superadmin` 角色。

---

## WebSocket 协议

### 连接建立

```
GET /console/ws
Upgrade: websocket
Cookie: lsdc_session=<signed>
```

服务端在执行协议升级前会校验会话 Cookie。未认证的升级请求将收到 HTTP 401。

### 消息格式

所有消息均为带有信封结构的 JSON 文本帧：

```json
{ "type": "<message_type>", "data": { ... } }
```

### 消息类型（服务端 → 客户端）

| 类型 | 说明 | 数据字段 |
|---|---|---|
| `metrics` | 实时指标快照（每秒推送一次） | `activeSessions`、`validationsPerSec`、`passRate`、`poolEpoch`、`timestamp` |
| `session_terminated` | 某个会话被强制终止 | `sessionID`、`actor`、`timestamp` |
| `pool_swapped` | 池切换已完成 | `newEpoch`、`timestamp` |
| `config_changed` | 已应用配置热重载 | `diff` 对象、`timestamp` |
| `admin_event` | 管理员账户已创建/更新/删除 | `action`、`target`、`actor`、`timestamp` |

### 重连策略

前端采用指数退避策略，从 1 秒开始，上限为 30 秒。重连成功后，服务端会立即发送最新的 `metrics` 快照，确保仪表盘不显示过期数据。

### 扇出模型

`WSBroadcaster` 维护活跃连接注册表。每个客户端拥有一个有界发送通道（容量为 256 条消息）。如果某个客户端的通道已满（慢消费者），则丢弃最旧消息而不会阻塞客户端。失效连接通过写入错误检测并从注册表中移除。

---

## API 参考

所有端点均需有效的 `lsdc_session` Cookie。状态变更端点还需携带 `X-CSRF-Token` 请求头。

| 方法 | 路径 | 角色 | 说明 |
|---|---|---|---|
| `POST` | `/console/login` | — | 身份认证并签发会话 Cookie |
| `POST` | `/console/logout` | 任意 | 注销会话并清除 Cookie |
| `GET` | `/console/ws` | 任意 | 升级为实时指标 WebSocket 连接 |
| `GET` | `/console/api/sessions` | admin | 列出活跃的 CAPTCHA 会话 |
| `GET` | `/console/api/sessions/{id}` | admin | 获取单个会话详情 |
| `POST` | `/console/api/sessions/{id}/terminate` | admin | 强制终止某个会话 |
| `GET` | `/console/api/metrics` | admin | 当前指标快照（REST 回退接口） |
| `GET` | `/console/api/config` | admin | 当前配置快照 |
| `PUT` | `/console/api/config` | admin | 热重载配置字段 |
| `POST` | `/console/api/pool/swap` | admin | 将池切换任务加入队列 |
| `GET` | `/console/api/admins` | superadmin | 列出管理员账户 |
| `POST` | `/console/api/admins` | superadmin | 创建管理员账户 |
| `PUT` | `/console/api/admins/{id}` | superadmin | 更新管理员账户 |
| `DELETE` | `/console/api/admins/{id}` | superadmin | 删除管理员账户 |
| `GET` | `/console/api/audit` | admin | 分页查询审计日志 |

所有响应均使用 `Content-Type: application/json`。错误响应格式如下：

```json
{ "error": "<machine-readable code>", "message": "<human description>" }
```

---

## 前端架构

React 前端使用 Vite 构建，产物位于 `web/console/dist/`，并通过 `embed.FS` 内嵌进二进制文件中提供服务。

### 页面列表

| 路由 | 组件 | 说明 |
|---|---|---|
| `/console/login` | `LoginPage` | 用户名 + 密码登录表单 |
| `/console/dashboard` | `DashboardPage` | 实时指标图表（Recharts） |
| `/console/sessions` | `SessionsPage` | 活跃会话列表及终止按钮 |
| `/console/pool` | `PoolPage` | 当前池纪元展示与切换触发器 |
| `/console/config` | `ConfigPage` | 带校验的可编辑配置字段 |
| `/console/admins` | `AdminsPage` | 管理员账户管理（仅限 superadmin） |
| `/console/audit` | `AuditPage` | 分页审计日志查看器 |

### 状态管理

- **服务端状态**：所有 REST API 数据均由 React Query 管理（缓存、窗口聚焦时重新拉取）
- **实时数据**：WebSocket 消息分发到 Zustand store；图表订阅对应的 store 切片
- **认证状态**：CSRF 令牌和角色保存在 Zustand 中，从登录响应初始化；登出或收到 401 时清空

### 组件树（简略）

```
App
├── AuthGuard (收到 401 时重定向至 /login)
├── Layout (侧边栏导航 + 顶部栏)
│   ├── DashboardPage
│   │   ├── MetricsChart (Recharts LineChart)
│   │   ├── PassRateGauge
│   │   └── FraudScoreHistogram
│   ├── SessionsPage
│   │   └── SessionTable (含 TerminateButton)
│   ├── PoolPage
│   │   └── SwapForm
│   ├── ConfigPage
│   │   └── ConfigForm (react-hook-form + zod)
│   ├── AdminsPage
│   │   └── AdminTable (含 CreateAdminModal)
│   └── AuditPage
│       └── AuditLogTable (分页)
└── WebSocketProvider (管理 WS 生命周期，向 Zustand 分发消息)
```

---

## 审计日志

每一次管理员操作都会作为结构化 JSON Lines 条目追加写入审计日志文件（路径：`${LSDC_DATA_PATH}/audit.log`；未设置 `LSDC_DATA_PATH` 时默认使用 `${LSDC_POOL_PATH}/audit.log`）。

### 条目格式

```json
{
  "timestamp": "2026-03-24T12:34:56.789Z",
  "actor":     "admin@example.com",
  "action":    "session_terminate",
  "target":    "sess_abc123",
  "result":    "success",
  "remoteIP":  "10.0.0.5",
  "details":   {}
}
```

### 记录的操作类型

| 操作 | 触发条件 |
|---|---|
| `login` | 登录成功 |
| `login_fail` | 登录尝试失败 |
| `account_locked` | 连续 5 次失败后账户被锁定 |
| `logout` | 显式登出 |
| `session_expired` | 控制台会话过期 |
| `session_terminate` | 管理员强制终止 CAPTCHA 会话 |
| `pool_swap` | 池切换入队及执行结果 |
| `config_change` | 应用配置热重载（包含变更差异 diff） |
| `admin_created` | 创建新管理员账户 |
| `admin_updated` | 更新管理员账户 |
| `admin_deleted` | 删除管理员账户 |

### 保留策略与展示

- 日志文件为仅追加模式（`O_APPEND`）；任何条目都不会被修改或删除。
- 内存中维护容量为 1000 的环形缓冲区，供 `/console/api/audit` 端点查询。早于环形缓冲区范围的条目仅能从日志文件中获取。
- 日志写入错误会输出至 stderr，但绝不向上传播给调用方；对应业务操作照常继续执行。
