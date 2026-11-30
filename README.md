<p align="center">
  <img src="docs/logo.jpg" alt="LSDC Logo" width="140" height="140" />
</p>

<h1 align="center">LSDC — Live-Stream Dynamic Challenge</h1>

<p align="center">
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.22+" /></a>
  <a href="https://github.com/pion/webrtc"><img src="https://img.shields.io/badge/WebRTC-pion%2Fv3-333333?logo=webrtc&logoColor=white" alt="WebRTC pion/v3" /></a>
  <a href="https://react.dev/"><img src="https://img.shields.io/badge/Console-React%2018%20%2B%20TypeScript-61DAFB?logo=react&logoColor=black" alt="React 18 + TypeScript" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-green.svg" alt="License: MIT" /></a>
</p>

<p align="center">
  <strong>English</strong> | <a href="README.zh-CN.md">简体中文</a>
</p>

**LSDC** is a self-hosted, WebRTC-based CAPTCHA system that defeats automated bots using real-time H.264 video challenges, RTCP latency-bound frame validation, perceptual CIELAB decoy filtering, and pointer behavioral biometrics.

A single static Go binary (`CGO_ENABLED=0`) serves both the WebRTC CAPTCHA engine and an embedded React admin console with live WebSocket metrics, hot/cold pool rotation, session control, and immutable audit logging.

---

## Key Features

- **Real-time H.264 video challenges** — Streams 320×240, 10 FPS H.264 Annex-B video over WebRTC (`pion/webrtc/v3`), rendered offline with 3D Perlin noise (no periodic `sin(t)` patterns).
- **Perceptual CIELAB pulse vs. decoy frames** — Active pulse segments require CIELAB $\Delta L^* \ge 30$ and $\Delta C^* \ge 15$ against the background; decoy frames ($\Delta L^* < 15$) are rejected during validation.
- **Zero-copy `mmap` NALU pool with hot/cold swap** — Pre-encoded `.h264` + fixed-width `.idx` pools are CRC32-verified on load and per read, and can be rotated live without dropping active sessions.
- **7-stage validation pipeline** — Enforces single-use nonces, pool epoch binding, RTCP RTT-compensated frame windows ($\pm 2$ frames), decoy rejection, pixel-accurate ring geometry, and 4-signal behavioral scoring.
- **Embedded Admin Console** — Single-binary React 18 SPA at `/console/` with HMAC-SHA256 cookies, double-submit CSRF, bcrypt ($\text{cost} \ge 12$), brute-force lockout, JSONL audit logs, and 1-second WebSocket metrics.
- **Cloud-native & hardened** — Multi-stage Dockerfile (`distroless/static:nonroot`), Docker Compose, and Kubernetes manifests (PVC, Job, Deployment, HPA, probes).

---

## How It Works

```text
Browser (lsdc-captcha)              LSDC Server                        NALU Pool (mmap)
        │                                │                                     │
        │  POST /offer (SDP offer)       │                                     │
        ├───────────────────────────────►│  Create session + single-use nonce  │
        │  SDP answer                    │  Stamp pool_epoch                   │
        │◄───────────────────────────────┤                                     │
        │                                │                                     │
        │  ICE / DTLS / SRTP handshake   │                                     │
        ├───────────────────────────────►│                                     │
        │                                │                                     │
        │  DataChannel "captcha"         │                                     │
        │  { type: "challenge", nonce }  │                                     │
        │◄───────────────────────────────┤                                     │
        │                                │                                     │
        │  H.264 RTP stream (10 FPS) ◄───┼──── CRC32-verified NALU read ───────┤
        │  (3D Perlin ring + pulses)     │     Track ServerFrame + RTCP RTT    │
        │                                │                                     │
        │  DataChannel "captcha"         │                                     │
        │  { nonce, reportedFrame,       │  7-stage validation:                │
        │    clickX, clickY,             │  1. Single-use nonce                │
        │    timingSamples, behavioral } │  2. Pool epoch match                │
        ├───────────────────────────────►│  3. RTT frame mapping (RTT/2)       │
        │                                │  4. Temporal window (±2 frames)     │
        │  { type: "result", pass,       │  5. Pulse ΔL* + 320×240 ring check  │
        │    token, reason, escalate }   │  6. Behavioral biometrics (4 sigs)  │
        │◄───────────────────────────────┤  7. Pass / Escalate / Reject        │
```

### 7-Stage Validation Pipeline

| Stage | Check | Details |
|------:|-------|---------|
| 1 | **Nonce** | Cryptographically random, single-use, invalidated on first attempt. |
| 2 | **Pool Epoch** | Session's `pool_epoch` must match the active hot pool epoch. |
| 3 | **RTT Compensation** | Computes `expectedFrame = ServerFrame - round(RTT / 2 / 100ms)` from live RTCP Receiver Reports. |
| 4 | **Temporal Tolerance** | Requires `|ReportedFrame - expectedFrame| <= ToleranceFrames` (default `2`). |
| 5 | **Luminance & Geometry** | Rejects decoy frames (`DeltaL* < 30`) and verifies the click maps onto the rendered 320×240 ring (`70–100 px`, `±30°`). |
| 6 | **Behavioral Biometrics** | Weighted score combining curvature entropy, Fitts's Law deviation, speed CV, and post-click pause. |
| 7 | **Decision** | Issues an HMAC-SHA256 signed verification token (`Pass`), triggers escalation (`Escalate`), or rejects (`Reject`). |

---

## Quick Start

> **Platform note:** The server uses POSIX `mmap` (`syscall.Mmap`) for zero-copy NALU pool reads and targets **Linux / macOS / Docker / Kubernetes**. On Windows, run via Docker or WSL2.

### Option 1 — Docker Compose (Recommended)

```bash
docker compose -f deploy/docker-compose.yml up -d
```

The `producer` service generates an initial NALU pool into a shared volume and exits; `server` starts automatically once the pool is ready.

- **Admin Console:** `http://localhost:8099/console/`
- **Default dev credentials:** `admin` / `changeme123456` (change before exposing publicly)
- **Health probes:** `GET /healthz`, `GET /readyz`

Tear down and remove volumes:

```bash
docker compose -f deploy/docker-compose.yml down -v
```

### Option 2 — Local Go (Linux / macOS)

**Prerequisites:** Go 1.22+, Node.js 20+, `ffmpeg` in `$PATH`.

```bash
# 1. Build frontend assets (embeds admin console into internal/console/dist)
make frontend

# 2. Generate a NALU pool (360 frames = 36s loop at 10 FPS)
go run ./cmd/producer --out /tmp/lsdc-pool --frames 360

# 3. Start the server
export LSDC_POOL_PATH=/tmp/lsdc-pool
export LSDC_DATA_PATH=/tmp/lsdc-data
export LSDC_CONSOLE_SECRET="$(openssl rand -base64 32)"
export LSDC_ADMIN_SEED_USER=admin
export LSDC_ADMIN_SEED_PASS=changeme123456
export LSDC_DEV=true
go run ./cmd/server
```

### Option 3 — Kubernetes

```bash
# Build images
docker build --target producer -t lsdc-producer:latest .
docker build --target server   -t lsdc-server:latest   .

# Update deploy/k8s/secret.yaml with production secrets, then deploy
./scripts/deploy.sh
```

See [`docs/deploy.md`](docs/deploy.md) for rolling updates, pool rotation, and rollback procedures.

---

## Browser Client SDK

The TypeScript client in `web/captcha/` exposes a single async entry point:

```ts
import { solveCaptcha } from "./web/captcha/src";

const container = document.getElementById("captcha-box")!;
const result = await solveCaptcha(container, "/offer");

if (result.pass) {
  console.log("Verified! Token:", result.token);
} else if (result.escalate) {
  console.log("Secondary challenge required");
} else {
  console.log("Rejected:", result.reason);
}
```

---

## Project Layout

```text
.
├── cmd/
│   ├── server/          # Main HTTP + WebRTC + Admin Console server binary
│   ├── producer/        # Offline NALU pool generator (3D Perlin + ffmpeg)
│   ├── calibrate/       # Behavioral scorer evaluation & weight calibration CLI
│   └── nosh/            # Non-interactive /bin/sh stub for distroless server image
├── internal/
│   ├── color/           # CIELAB color space conversions (DeltaL*, DeltaC*)
│   ├── config/          # YAML + environment variable configuration loader
│   ├── console/         # Embedded SPA + auth, REST API, WebSocket, audit log, store
│   ├── encoder/         # Pipelined ffmpeg H.264 Annex-B encoder wrapper
│   ├── health/          # /healthz and /readyz handlers
│   ├── metrics/         # Lock-free atomic metrics collector (1s snapshots)
│   ├── pool/            # mmap NALU pool, 24-byte .idx reader, hot/cold swap
│   ├── renderer/        # 320×240 3D Perlin noise ring & pulse renderer
│   ├── session/         # TTL session store + single-use nonce store
│   ├── validator/       # 7-stage validation pipeline + behavioral scorer
│   └── webrtc/          # pion/webrtc v3 server, RTCP RTT reader, rate limiter
├── web/
│   ├── captcha/         # TypeScript WebRTC client SDK + Playwright E2E specs
│   └── console/         # React 18 + TypeScript + Tailwind + Recharts admin SPA
├── deploy/
│   ├── docker-compose.yml
│   ├── lsdc.yaml        # Default tuning configuration
│   └── k8s/             # Kubernetes manifests
├── docs/                # Architecture, interfaces, console, deploy, Mermaid diagrams
├── scripts/             # deploy.sh and pool verification utility
├── testdata/            # Synthetic behavioral corpus (human & bot JSONL)
├── Dockerfile           # Multi-stage build (producer + distroless server)
└── Makefile             # Build, test, frontend, E2E, Docker, and clean targets
```

---

## Configuration

All settings can be configured via environment variables (which override `deploy/lsdc.yaml` loaded via `LSDC_CONFIG`).

### Required

| Variable | Description |
|----------|-------------|
| `LSDC_CONSOLE_SECRET` | HMAC-SHA256 signing secret (**min 32 bytes**; server refuses to start otherwise). |
| `LSDC_POOL_PATH` | Directory containing `pool.h264` and `pool.idx`. Required for `/readyz` to return `200`. |

### Optional

| Variable | Default | Description |
|----------|---------|-------------|
| `LSDC_DATA_PATH` | `LSDC_POOL_PATH` | Directory for `admins.json` and `audit.log` (set separately to mount pool read-only). |
| `LSDC_ADDR` | `0.0.0.0:8099` | HTTP listen address. |
| `LSDC_DEV` | `false` | Localhost-only ICE candidates and relaxed dev defaults. |
| `LSDC_CONFIG` | *(none)* | Path to YAML tuning file (e.g. `deploy/lsdc.yaml`). |
| `LSDC_ADMIN_BCRYPT_COST` | `12` | bcrypt work factor (minimum `12`). |
| `LSDC_ADMIN_SEED_USER` | *(none)* | Initial superadmin username (first run only). |
| `LSDC_ADMIN_SEED_PASS` | *(none)* | Initial superadmin password (first run only). |

### Tuning Parameters (`deploy/lsdc.yaml`)

| Key | Default | Range | Description |
|-----|---------|-------|-------------|
| `max_sessions` | `10000` | `1–1000000` | Max concurrent CAPTCHA sessions |
| `session_ttl` | `30s` | `10s–120s` | Session lifetime before expiry |
| `tolerance_frames` | `2` | `1–5` | Temporal answer window (`±N` frames) |
| `behavior_threshold` | `0.70` | `0.50–0.99` | Behavioral escalation threshold |
| `rate_limit_per_min` | `10` | `1–1000` | Per-IP `/offer` rate limit |
| `dc_msg_rate_limit` | `10` | `1–1000` | Per-session DataChannel message limit/min |
| `pool_swap_interval_min` | `10` | `1–1440` | Pool rotation interval |

---

## API Overview

### Public Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/offer` | WebRTC SDP offer/answer exchange |
| `GET` | `/healthz` | Liveness probe (`200`) |
| `GET` | `/readyz` | Readiness probe (`200` when pool loaded, `503` otherwise) |

### Admin Console Endpoints (`/console/api/*`)

All admin routes require an authenticated HMAC-signed session cookie; mutating requests also require the `X-CSRF-Token` double-submit header.

- **Auth:** `POST /login`, `POST /logout`, `GET /me`
- **Sessions:** `GET /sessions`, `DELETE /sessions/{id}`
- **Pool:** `GET /pool`, `POST /pool/swap`
- **Config:** `GET /config`, `PATCH /config`
- **Metrics & Audit:** `GET /metrics`, `GET /audit`, `WS /console/ws`
- **Admins (superadmin):** `GET /admins`, `POST /admins`, `PUT /admins/{id}/password`, `DELETE /admins/{id}`

Full specification: [`docs/console.md`](docs/console.md) and [`docs/interfaces.md`](docs/interfaces.md).

---

## Development & Testing

```bash
make              # Install frontend deps, build SPAs, compile Go packages
make test         # Run Go unit tests (CGO_ENABLED=0)
make test-race    # Run Go tests with race detector
make lint         # Run go vet ./...
make frontend     # Build web/captcha and web/console (copies into internal/console/dist)
make clean        # Clean build outputs, caches, node_modules, and test artifacts
```

### Behavioral Calibration

Evaluate or grid-search weights against labeled pointer corpora:

```bash
go run ./cmd/calibrate --optimize
```

### E2E Tests

```bash
make playwright-setup
make test-e2e
```

See [`docs/testing.md`](docs/testing.md) for integration tests and fuzz targets.

---

## Security Model

- **Replay & spoof resistance:** Single-use nonces, `pool_epoch` binding, and RTCP-compensated `ServerFrame` verification.
- **Pool integrity:** Every NALU is CRC32-verified on load and on every read; pool volumes can be mounted read-only.
- **Admin hardening:** Constant-time HMAC verification (`hmac.Equal`), double-submit CSRF, bcrypt ($\text{cost} \ge 12$), 5-attempt lockout, and append-only JSONL audit logging.
- **Minimal container surface:** Static `CGO_ENABLED=0` binaries running as non-root (`uid 65534`) on `distroless/static:nonroot`.

---

## Documentation

- [Architecture Specification](docs/architecture.md)
- [Interfaces & Wire Protocols](docs/interfaces.md)
- [Admin Console Reference](docs/console.md)
- [Deployment & Operations](docs/deploy.md)
- [Testing Guide](docs/testing.md)

---

## Copyright & License

Copyright © 2026 **Liu Han** (<18810302@qq.com>) and **ChuangCache Ltd.** Jointly owned.

Released under the [MIT License](LICENSE).
