# LSDC Admin Console Reference

> **Language:** **English** | [简体中文](zh-CN/console.md)

## Overview

The LSDC admin console is a web-based operations interface embedded in the main
`lsdc` binary. It shares the same HTTP listener as the CAPTCHA engine (default
`0.0.0.0:8099`) and is served under the `/console/` path prefix.

**Architecture**: Go backend handlers (`internal/console/*`) serve a
pre-built React + TypeScript SPA from an embedded `embed.FS`. No separate
server process or reverse proxy is required. The frontend communicates with the
backend via REST API calls and a persistent WebSocket connection.

**Access**: The console is intended for human operators only. It is protected
by cookie-based authentication and CSRF enforcement on all state-changing
requests. There are no public-facing CAPTCHA client APIs under `/console/`.

---

## Authentication

### Session cookie

On successful login the server issues a signed session cookie:

```
Set-Cookie: lsdc_session=<token>; HttpOnly; Secure; SameSite=Strict; Max-Age=1800
```

- **Token**: 32 random bytes, base64url-encoded
- **Signing**: HMAC-SHA256 keyed with `LSDC_CONSOLE_SECRET` (min 32 bytes)
- **Expiry**: 30 minutes from last activity; renewed on each authenticated request
- **Flags**: `HttpOnly` (no JS access), `Secure` (HTTPS only), `SameSite=Strict`
  (no cross-site sending)

### CSRF double-submit

All state-changing requests (POST, PUT, DELETE, PATCH) require a CSRF token:

1. On login, the server generates a random 32-byte hex CSRF token and returns
   it in the `X-CSRF-Token` response header.
2. The frontend stores the token in memory (not in a cookie or localStorage)
   and sends it in the `X-CSRF-Token` request header on every state-changing
   call.
3. The server validates that the header token matches the value stored in the
   console session.
4. Requests missing the header, or with a mismatched token, receive HTTP 403.

### bcrypt password hashing

All admin passwords are stored as bcrypt hashes. The cost factor is set via
`LSDC_ADMIN_BCRYPT_COST` (default 12, minimum 12). Passwords are never stored
in plaintext or reversibly encrypted.

### Lockout policy

| Condition | Action |
|---|---|
| 5 consecutive failed login attempts | Account locked for 15 minutes |
| Login attempt while locked | Rejected immediately; `retryAfter` returned |
| Successful login | Fail counter reset |

Every failed attempt and every lockout event is written to the audit log.

### Session expiry and logout

- Sessions expire after 30 minutes of inactivity.
- Explicit logout via `POST /console/logout` invalidates the session immediately.
- On expiry or logout the session cookie is cleared (`Max-Age=0`).

---

## Authorization

Two roles exist:

| Role | Capabilities |
|---|---|
| `admin` | All read operations; force-terminate sessions; trigger pool swap; edit config |
| `superadmin` | All `admin` capabilities + create/update/delete admin accounts |

Role is stored in the `AdminStore` alongside the bcrypt hash. The initial seed
account (`LSDC_ADMIN_SEED_USER` / `LSDC_ADMIN_SEED_PASS`) is created as
`superadmin` on first run.

All routes under `/console/api/` require a valid session cookie. Routes that
create, modify, or delete admin accounts additionally require `superadmin` role.

---

## WebSocket Protocol

### Connection

```
GET /console/ws
Upgrade: websocket
Cookie: lsdc_session=<signed>
```

The server validates the session cookie before upgrading. Unauthenticated
upgrade requests receive HTTP 401.

### Message format

All messages are JSON text frames with an envelope:

```json
{ "type": "<message_type>", "data": { ... } }
```

### Message types (server → client)

| Type | Description | Data fields |
|---|---|---|
| `metrics` | Live metrics snapshot (1s cadence) | `activeSessions`, `validationsPerSec`, `passRate`, `poolEpoch`, `timestamp` |
| `session_terminated` | A session was force-terminated | `sessionID`, `actor`, `timestamp` |
| `pool_swapped` | Pool swap completed | `newEpoch`, `timestamp` |
| `config_changed` | Config hot-reload applied | `diff` object, `timestamp` |
| `admin_event` | Admin account created/updated/deleted | `action`, `target`, `actor`, `timestamp` |

### Reconnection strategy

The frontend uses exponential back-off starting at 1s, capping at 30s. On
reconnect the server sends the latest `metrics` snapshot immediately so the
dashboard does not show stale data.

### Fan-out model

`WSBroadcaster` maintains a registry of active connections. Each client has a
buffered send channel (capacity 256 messages). If a client's channel is full
(slow consumer), the oldest message is dropped and the client is not blocked.
Dead connections are detected by write errors and removed from the registry.

---

## API Reference

All endpoints require a valid `lsdc_session` cookie. State-changing endpoints
additionally require the `X-CSRF-Token` header.

| Method | Path | Role | Description |
|---|---|---|---|
| `POST` | `/console/login` | — | Authenticate and issue session cookie |
| `POST` | `/console/logout` | any | Invalidate session and clear cookie |
| `GET` | `/console/ws` | any | WebSocket upgrade for live metrics |
| `GET` | `/console/api/sessions` | admin | List active CAPTCHA sessions |
| `GET` | `/console/api/sessions/{id}` | admin | Get single session detail |
| `POST` | `/console/api/sessions/{id}/terminate` | admin | Force-terminate a session |
| `GET` | `/console/api/metrics` | admin | Current metrics snapshot (REST fallback) |
| `GET` | `/console/api/config` | admin | Current config snapshot |
| `PUT` | `/console/api/config` | admin | Hot-reload config fields |
| `POST` | `/console/api/pool/swap` | admin | Enqueue a pool swap |
| `GET` | `/console/api/admins` | superadmin | List admin accounts |
| `POST` | `/console/api/admins` | superadmin | Create admin account |
| `PUT` | `/console/api/admins/{id}` | superadmin | Update admin account |
| `DELETE` | `/console/api/admins/{id}` | superadmin | Delete admin account |
| `GET` | `/console/api/audit` | admin | Paginated audit log |

All responses use `Content-Type: application/json`. Errors follow:

```json
{ "error": "<machine-readable code>", "message": "<human description>" }
```

---

## Frontend Architecture

The React frontend is built with Vite and served from `web/console/dist/`
embedded into the binary via `embed.FS`.

### Pages

| Route | Component | Description |
|---|---|---|
| `/console/login` | `LoginPage` | Username + password form |
| `/console/dashboard` | `DashboardPage` | Live metrics charts (Recharts) |
| `/console/sessions` | `SessionsPage` | Active session list with terminate button |
| `/console/pool` | `PoolPage` | Current pool epoch, swap trigger |
| `/console/config` | `ConfigPage` | Editable config fields with validation |
| `/console/admins` | `AdminsPage` | Admin account management (superadmin only) |
| `/console/audit` | `AuditPage` | Paginated audit log viewer |

### State management

- **Server state**: React Query for all REST API data (caching, refetch on focus)
- **Live data**: WebSocket messages dispatched into a Zustand store; charts
  subscribe to the store slice
- **Auth state**: CSRF token and role stored in Zustand, hydrated from login
  response; cleared on logout or 401

### Component tree (abbreviated)

```
App
├── AuthGuard (redirects to /login on 401)
├── Layout (sidebar nav + header)
│   ├── DashboardPage
│   │   ├── MetricsChart (Recharts LineChart)
│   │   ├── PassRateGauge
│   │   └── FraudScoreHistogram
│   ├── SessionsPage
│   │   └── SessionTable (with TerminateButton)
│   ├── PoolPage
│   │   └── SwapForm
│   ├── ConfigPage
│   │   └── ConfigForm (react-hook-form + zod)
│   ├── AdminsPage
│   │   └── AdminTable (with CreateAdminModal)
│   └── AuditPage
│       └── AuditLogTable (paginated)
└── WebSocketProvider (manages WS lifecycle, dispatches to Zustand)
```

---

## Audit Logging

Every admin action is recorded as a structured JSON Lines entry appended to the
audit log file (path: `${LSDC_DATA_PATH}/audit.log`; defaults to `${LSDC_POOL_PATH}/audit.log` when `LSDC_DATA_PATH` is unset).

### Entry format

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

### Logged actions

| Action | Trigger |
|---|---|
| `login` | Successful login |
| `login_fail` | Failed login attempt |
| `account_locked` | Account locked after 5 failures |
| `logout` | Explicit logout |
| `session_expired` | Console session expired |
| `session_terminate` | Admin force-terminated a CAPTCHA session |
| `pool_swap` | Pool swap enqueued and result |
| `config_change` | Config hot-reload applied (includes diff) |
| `admin_created` | New admin account created |
| `admin_updated` | Admin account updated |
| `admin_deleted` | Admin account deleted |

### Retention and display

- The log file is append-only (`O_APPEND`); no entries are ever modified or deleted.
- An in-memory ring buffer (capacity 1000) is maintained for the `/console/api/audit`
  endpoint. Entries older than the ring buffer are available only from the file.
- Log write errors are reported to stderr but never propagate to the caller;
  the operation proceeds regardless.
