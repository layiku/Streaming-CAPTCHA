> **Language:** **English** | [简体中文](../zh-CN/diagrams/sequence-console.md)

# LSDC Sequence Diagrams: Admin Console Flows

Security mechanisms: bcrypt password hashing, CSRF double-submit tokens,
HttpOnly + SameSite=Strict cookies, AuditLog for all admin actions,
account lockout after 5 failed login attempts.

---

## SEQ-CON-1: Login Flow

```mermaid
sequenceDiagram
    participant AB as Admin Browser
    participant AH as AuthHandler
    participant AS as AdminStore
    participant AL as AuditLog
    participant SS as ConsoleSessionStore

    AB->>AH: POST /console/login<br/>{username, password}

    activate AH
    AH->>AS: LookupUser(username)
    AS-->>AH: AdminUser{id, bcryptHash, role, failCount, lockedUntil}

    Note over AH: bcrypt verification (cost >= 12, ~1.4s)
    AH->>AH: bcrypt.CompareHashAndPassword<br/>(hash, password) — cost >= 12
    AH-->>AH: match ✓

    AH->>AS: ResetFailCount(userID)
    AH->>SS: CreateConsoleSession(userID, role)
    SS-->>AH: sessionToken (random 32 bytes)

    AH->>AH: sign cookie: HMAC-SHA256(sessionToken, LSDC_CONSOLE_SECRET)
    AH->>AH: generate CSRF token (random 32 bytes hex)
    AH->>SS: StoreCSRF(sessionToken, csrfToken)

    AH->>AL: AuditLog.Append({actor:username,<br/> action:"login", result:"success"})

    AH-->>AB: 303 redirect /console/dashboard<br/>Set-Cookie: session=[signed]<br/>  HttpOnly · Secure · SameSite=Strict<br/>X-CSRF-Token: [csrfToken]
    deactivate AH
```

---

## SEQ-CON-2: Failed Login and Account Lockout

```mermaid
sequenceDiagram
    participant AB as Admin Browser
    participant AH as AuthHandler
    participant AS as AdminStore
    participant AL as AuditLog

    AB->>AH: POST /console/login<br/>{username, wrongPassword}

    AH->>AS: LookupUser(username)
    AS-->>AH: AdminUser{failCount:4, lockedUntil:nil}

    AH->>AH: bcrypt.CompareHashAndPassword → mismatch ✗

    Note over AH,AS: Account lockout sequence
    AH->>AS: IncrementFailCount(userID)
    AS-->>AH: failCount = 5

    AH->>AH: failCount >= 5 → lock account

    AH->>AS: LockUntil(userID, now+15min)
    AH->>AL: AuditLog.Append({actor:username,<br/> action:"login_fail",<br/> result:"account_locked",<br/> lockedUntil: now+15min})

    AH-->>AB: 401 Unauthorized<br/>{error:"account_locked", retryAfter:900}

    Note over AB,AH: Subsequent login attempts while locked
    loop while account locked
        AB->>AH: POST /console/login (any password)
        AH->>AS: LookupUser(username)
        AS-->>AH: AdminUser{lockedUntil: future}
        AH->>AH: now < lockedUntil → reject immediately
        AH->>AL: AuditLog.Append({action:"login_blocked",<br/> reason:"account_locked"})
        AH-->>AB: 401 {error:"account_locked", retryAfter: remaining}
    end
```

---

## SEQ-CON-3: WebSocket Live Metrics

```mermaid
sequenceDiagram
    participant AB as Admin Browser
    participant AH as AuthHandler
    participant WS as WSBroadcaster
    participant MC as MetricsCollector

    AB->>WS: GET /console/ws<br/>Upgrade: websocket<br/>Cookie: session=[signed]

    WS->>AH: ValidateCookie(cookie)
    AH-->>WS: identity ok

    WS->>WS: Upgrade to WebSocket
    WS->>WS: Register client conn (buffered ch 256)
    WS-->>AB: 101 Switching Protocols

    loop every 1 second
        activate MC
        MC->>MC: snapshot{activeSessions, validationsPerSec,<br/> passRate, poolEpoch, timestamp}
        MC->>WS: channel send MetricsSnapshot
        deactivate MC
        WS->>WS: fan-out to all registered clients
        WS->>AB: WebSocket text frame<br/>{"type":"metrics","data":{...snapshot}}
        AB->>AB: update dashboard charts
    end

    Note over AB,WS: Client disconnects (tab close / network loss)
    AB--xWS: TCP close / WebSocket close frame
    WS->>WS: write error detected
    WS->>WS: deregister + close client channel
```

---

## SEQ-CON-4: Force-Terminate Session

```mermaid
sequenceDiagram
    participant AB as Admin Browser
    participant AH as AuthHandler
    participant CA as ConsoleAPIHandler
    participant AL as AuditLog
    participant SS as SessionStore
    participant DCH as DataChannelHandler
    participant B as CAPTCHA Client

    AB->>CA: POST /console/api/sessions/{id}/terminate<br/>Cookie: session=[signed]<br/>X-CSRF-Token: [token]

    CA->>AH: ValidateCookie(cookie)
    AH-->>CA: identity ok (admin role)
    CA->>AH: ValidateCSRF(token, sessionToken)
    AH-->>CA: CSRF ok

    CA->>AL: AuditLog.Append({actor:adminUser,<br/> action:"session_terminate",<br/> target:sessionID, result:"pending"})

    CA->>SS: ForceTerminate(sessionID)
    SS->>SS: context.Cancel(sessionID)
    SS-->>CA: ok

    Note over DCH: session context cancelled
    DCH->>B: DataChannel msg<br/>{type:"result", pass:false,<br/> reason:"session_terminated"}
    DCH->>DCH: exit goroutine

    CA->>AL: AuditLog.Append({result:"success"})
    CA-->>AB: 200 OK
```

---

## SEQ-CON-5: Live Config Edit

```mermaid
sequenceDiagram
    participant AB as Admin Browser
    participant AH as AuthHandler
    participant CA as ConsoleAPIHandler
    participant AL as AuditLog
    participant CFG as Config

    AB->>CA: PUT /console/api/config<br/>Cookie: session=[signed]<br/>X-CSRF-Token: [token]<br/>{noiseOctaves:6, toleranceFrames:2, ...}

    activate CA
    CA->>AH: ValidateCookie(cookie)
    AH-->>CA: identity ok
    CA->>AH: ValidateCSRF(token, sessionToken)
    AH-->>CA: CSRF ok

    CA->>CA: validate field types and ranges<br/>(noiseOctaves: 1-8, toleranceFrames: 1-5, ...)
    CA-->>CA: validation pass ✓

    CA->>CFG: Snapshot() — capture current config
    CFG-->>CA: oldConfig

    CA->>AL: AuditLog.Append({actor:adminUser,<br/> action:"config_change",<br/> diff: oldConfig vs newConfig})

    CA->>CFG: HotReload(newFields)
    CFG-->>CA: updatedConfig

    CA-->>AB: 200 OK {config: updatedConfig}
    deactivate CA
```

---

## SEQ-CON-6: Create Admin Account

```mermaid
sequenceDiagram
    participant AB as SuperAdmin Browser
    participant AH as AuthHandler
    participant CA as ConsoleAPIHandler
    participant AS as AdminStore
    participant AL as AuditLog

    AB->>CA: POST /console/api/admins<br/>Cookie: session=[signed]<br/>X-CSRF-Token: [token]<br/>{username, password, role:"admin"}

    activate CA
    CA->>AH: ValidateCookie(cookie)
    AH-->>CA: identity ok (superadmin role required)
    CA->>AH: ValidateCSRF(token, sessionToken)
    AH-->>CA: CSRF ok

    CA->>CA: validate username (unique, non-empty)<br/>validate password length >= 12

    CA->>CA: bcrypt.GenerateFromPassword<br/>(password, cost=LSDC_ADMIN_BCRYPT_COST >= 12)
    CA-->>CA: bcryptHash

    CA->>AS: CreateUser({username, bcryptHash, role})
    AS-->>CA: AdminUser{id, username, role, createdAt}

    CA->>AL: AuditLog.Append({actor:superAdmin,<br/> action:"admin_created",<br/> target:newUsername, role:role})

    CA-->>AB: 201 Created {id, username, role, createdAt}
    deactivate CA
```

---

## SEQ-CON-7: Session Expiry and Logout

```mermaid
sequenceDiagram
    participant AB as Admin Browser
    participant AH as AuthHandler
    participant SS as ConsoleSessionStore
    participant AL as AuditLog

    Note over AB,AH: Path A — idle timeout (30min)
    AB->>AH: GET /console/dashboard<br/>Cookie: session=[expired]
    AH->>SS: LookupConsoleSession(sessionToken)
    SS-->>AH: ErrSessionExpired (createdAt + 30min < now)
    AH->>AL: AuditLog.Append({action:"session_expired",<br/> actor:username})
    AH-->>AB: 401 Unauthorized
    AB->>AB: redirect to /console/login

    Note over AB,AH: Path B — explicit logout
    AB->>AH: POST /console/logout<br/>Cookie: session=[valid]<br/>X-CSRF-Token: [token]
    AH->>AH: ValidateCSRF(token, sessionToken)
    AH->>SS: InvalidateConsoleSession(sessionToken)
    SS-->>AH: ok
    AH->>AL: AuditLog.Append({actor:username,<br/> action:"logout", result:"success"})
    AH-->>AB: 303 redirect /console/login<br/>Set-Cookie: session=  Max-Age=0<br/>  (clear cookie)
```
