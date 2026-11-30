> **语言：** [English](../../diagrams/sequence-console.md) | **简体中文**

# LSDC 时序图：管理控制台流程

安全机制：bcrypt 密码哈希、CSRF 双重提交令牌、HttpOnly + SameSite=Strict Cookie、全部管理操作记录 `AuditLog`、连续 5 次登录失败触发账号锁定。

---

## SEQ-CON-1：登录流程

```mermaid
sequenceDiagram
    participant AB as 管理员浏览器
    participant AH as AuthHandler
    participant AS as AdminStore
    participant AL as AuditLog
    participant SS as ConsoleSessionStore

    AB->>AH: POST /console/login<br/>{username, password}

    activate AH
    AH->>AS: LookupUser(username)
    AS-->>AH: AdminUser{id, bcryptHash, role, failCount, lockedUntil}

    Note over AH: bcrypt 密码校验（cost >= 12，约 1.4s）
    AH->>AH: bcrypt.CompareHashAndPassword<br/>(hash, password) — cost >= 12
    AH-->>AH: 匹配 ✓

    AH->>AS: ResetFailCount(userID)
    AH->>SS: CreateConsoleSession(userID, role)
    SS-->>AH: sessionToken（随机 32 字节）

    AH->>AH: 签名 Cookie：HMAC-SHA256(sessionToken, LSDC_CONSOLE_SECRET)
    AH->>AH: 生成 CSRF 令牌（随机 32 字节十六进制）
    AH->>SS: StoreCSRF(sessionToken, csrfToken)

    AH->>AL: AuditLog.Append({actor:username,<br/> action:"login", result:"success"})

    AH-->>AB: 303 重定向 /console/dashboard<br/>Set-Cookie: session=[signed]<br/>  HttpOnly · Secure · SameSite=Strict<br/>X-CSRF-Token: [csrfToken]
    deactivate AH
```

---

## SEQ-CON-2：登录失败与账号锁定

```mermaid
sequenceDiagram
    participant AB as 管理员浏览器
    participant AH as AuthHandler
    participant AS as AdminStore
    participant AL as AuditLog

    AB->>AH: POST /console/login<br/>{username, wrongPassword}

    AH->>AS: LookupUser(username)
    AS-->>AH: AdminUser{failCount:4, lockedUntil:nil}

    AH->>AH: bcrypt.CompareHashAndPassword → 不匹配 ✗

    Note over AH,AS: 账号锁定流程
    AH->>AS: IncrementFailCount(userID)
    AS-->>AH: failCount = 5

    AH->>AH: failCount >= 5 → 锁定账号

    AH->>AS: LockUntil(userID, now+15min)
    AH->>AL: AuditLog.Append({actor:username,<br/> action:"login_fail",<br/> result:"account_locked",<br/> lockedUntil: now+15min})

    AH-->>AB: 401 Unauthorized<br/>{error:"account_locked", retryAfter:900}

    Note over AB,AH: 锁定期间的后续登录尝试
    loop 账号锁定期间
        AB->>AH: POST /console/login（任意密码）
        AH->>AS: LookupUser(username)
        AS-->>AH: AdminUser{lockedUntil: future}
        AH->>AH: now 未超过 lockedUntil → 立即拒绝
        AH->>AL: AuditLog.Append({action:"login_blocked",<br/> reason:"account_locked"})
        AH-->>AB: 401 {error:"account_locked", retryAfter: remaining}
    end
```

---

## SEQ-CON-3：WebSocket 实时指标

```mermaid
sequenceDiagram
    participant AB as 管理员浏览器
    participant AH as AuthHandler
    participant WS as WSBroadcaster
    participant MC as MetricsCollector

    AB->>WS: GET /console/ws<br/>Upgrade: websocket<br/>Cookie: session=[signed]

    WS->>AH: ValidateCookie(cookie)
    AH-->>WS: 身份验证通过

    WS->>WS: 升级为 WebSocket
    WS->>WS: 注册客户端连接（缓冲通道 256）
    WS-->>AB: 101 Switching Protocols

    loop 每 1 秒
        activate MC
        MC->>MC: snapshot{activeSessions, validationsPerSec,<br/> passRate, poolEpoch, timestamp}
        MC->>WS: channel 发送 MetricsSnapshot
        deactivate MC
        WS->>WS: 扇出推送至所有已注册客户端
        WS->>AB: WebSocket 文本帧<br/>{"type":"metrics","data":{...snapshot}}
        AB->>AB: 更新仪表盘图表
    end

    Note over AB,WS: 客户端断开（关闭标签页 / 网络中断）
    AB--xWS: TCP 关闭 / WebSocket 关闭帧
    WS->>WS: 检测到写入错误
    WS->>WS: 注销并关闭客户端通道
```

---

## SEQ-CON-4：强制终止会话

```mermaid
sequenceDiagram
    participant AB as 管理员浏览器
    participant AH as AuthHandler
    participant CA as ConsoleAPIHandler
    participant AL as AuditLog
    participant SS as SessionStore
    participant DCH as DataChannelHandler
    participant B as CAPTCHA 客户端

    AB->>CA: POST /console/api/sessions/{id}/terminate<br/>Cookie: session=[signed]<br/>X-CSRF-Token: [token]

    CA->>AH: ValidateCookie(cookie)
    AH-->>CA: 身份验证通过（admin 角色）
    CA->>AH: ValidateCSRF(token, sessionToken)
    AH-->>CA: CSRF 校验通过

    CA->>AL: AuditLog.Append({actor:adminUser,<br/> action:"session_terminate",<br/> target:sessionID, result:"pending"})

    CA->>SS: ForceTerminate(sessionID)
    SS->>SS: context.Cancel(sessionID)
    SS-->>CA: ok

    Note over DCH: 会话上下文已取消
    DCH->>B: DataChannel 消息<br/>{type:"result", pass:false,<br/> reason:"session_terminated"}
    DCH->>DCH: 退出 goroutine

    CA->>AL: AuditLog.Append({result:"success"})
    CA-->>AB: 200 OK
```

---

## SEQ-CON-5：在线配置编辑

```mermaid
sequenceDiagram
    participant AB as 管理员浏览器
    participant AH as AuthHandler
    participant CA as ConsoleAPIHandler
    participant AL as AuditLog
    participant CFG as Config

    AB->>CA: PUT /console/api/config<br/>Cookie: session=[signed]<br/>X-CSRF-Token: [token]<br/>{noiseOctaves:6, toleranceFrames:2, ...}

    activate CA
    CA->>AH: ValidateCookie(cookie)
    AH-->>CA: 身份验证通过
    CA->>AH: ValidateCSRF(token, sessionToken)
    AH-->>CA: CSRF 校验通过

    CA->>CA: 校验字段类型与取值范围<br/>(noiseOctaves: 1-8, toleranceFrames: 1-5, ...)
    CA-->>CA: 校验通过 ✓

    CA->>CFG: Snapshot() — 捕获当前配置
    CFG-->>CA: oldConfig

    CA->>AL: AuditLog.Append({actor:adminUser,<br/> action:"config_change",<br/> diff: oldConfig vs newConfig})

    CA->>CFG: HotReload(newFields)
    CFG-->>CA: updatedConfig

    CA-->>AB: 200 OK {config: updatedConfig}
    deactivate CA
```

---

## SEQ-CON-6：创建管理员账号

```mermaid
sequenceDiagram
    participant AB as 超级管理员浏览器
    participant AH as AuthHandler
    participant CA as ConsoleAPIHandler
    participant AS as AdminStore
    participant AL as AuditLog

    AB->>CA: POST /console/api/admins<br/>Cookie: session=[signed]<br/>X-CSRF-Token: [token]<br/>{username, password, role:"admin"}

    activate CA
    CA->>AH: ValidateCookie(cookie)
    AH-->>CA: 身份验证通过（需 superadmin 角色）
    CA->>AH: ValidateCSRF(token, sessionToken)
    AH-->>CA: CSRF 校验通过

    CA->>CA: 校验用户名（唯一、非空）<br/>校验密码长度 >= 12

    CA->>CA: bcrypt.GenerateFromPassword<br/>(password, cost=LSDC_ADMIN_BCRYPT_COST >= 12)
    CA-->>CA: bcryptHash

    CA->>AS: CreateUser({username, bcryptHash, role})
    AS-->>CA: AdminUser{id, username, role, createdAt}

    CA->>AL: AuditLog.Append({actor:superAdmin,<br/> action:"admin_created",<br/> target:newUsername, role:role})

    CA-->>AB: 201 Created {id, username, role, createdAt}
    deactivate CA
```

---

## SEQ-CON-7：会话过期与登出

```mermaid
sequenceDiagram
    participant AB as 管理员浏览器
    participant AH as AuthHandler
    participant SS as ConsoleSessionStore
    participant AL as AuditLog

    Note over AB,AH: 路径 A — 空闲超时（30 分钟）
    AB->>AH: GET /console/dashboard<br/>Cookie: session=[expired]
    AH->>SS: LookupConsoleSession(sessionToken)
    SS-->>AH: ErrSessionExpired（createdAt + 30min 早于 now）
    AH->>AL: AuditLog.Append({action:"session_expired",<br/> actor:username})
    AH-->>AB: 401 Unauthorized
    AB->>AB: 重定向至 /console/login

    Note over AB,AH: 路径 B — 主动登出
    AB->>AH: POST /console/logout<br/>Cookie: session=[valid]<br/>X-CSRF-Token: [token]
    AH->>AH: ValidateCSRF(token, sessionToken)
    AH->>SS: InvalidateConsoleSession(sessionToken)
    SS-->>AH: ok
    AH->>AL: AuditLog.Append({actor:username,<br/> action:"logout", result:"success"})
    AH-->>AB: 303 重定向 /console/login<br/>Set-Cookie: session=  Max-Age=0<br/>  （清除 Cookie）
```
