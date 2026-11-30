# CHANGELOG

All changes to LSDC are documented here.
This file MUST be updated before every `git commit`.
New entries are prepended (most recent at top).

## [fix] 2026-11-30 — Core CAPTCHA validation, WebRTC, and auth fixes

### Fixed
- `internal/validator/validator.go`: fixed Stage 5 spatial check (`clickInPulseSegment`) to convert normalised `[0, 1]` coordinates back to `320×240` pixel space before checking ring radius `[70, 100]` px and angle (fixing 4:3 distortion and 2× radius mismatch)
- `internal/validator/validator.go`, `internal/session/session.go`, `internal/webrtc/server.go`: tracked the server's latest streamed frame index (`Session.CurrentFrame`) and passed `ServerFrame` into `ValidateRequest` so Stage 3–4 validates `|ReportedFrame - (ServerFrame - rttFrames)| <= ToleranceFrames` using overflow-safe `absDiffInt64`
- `internal/validator/validator.go`: enforced Stage 5 pulse luminance check (`luminanceDelta >= 30.0`), rejecting decoy frames (`decoy_frame`)
- `internal/validator/behavioral.go`, `web/captcha/src/index.ts`: aligned mouse-move event type (`"move"`, with backend backward-compatibility for `"mousemove"`) and fixed curvature histogram binning
- `web/captcha/src/index.ts`: tracked real decoded video frames via `requestVideoFrameCallback` (with 10 FPS elapsed-time fallback) instead of incrementing on 60/120 Hz `requestAnimationFrame`
- `internal/webrtc/server.go`: acquired/released `HotColdPool` `RLock` per frame in `pushFrames` to avoid blocking new sessions during pool swaps; added `maxPlausibleRTTMs` (`10000` ms) upper bound on RTCP NTP RTT calculation
- `internal/console/auth/handler.go`: used `hmac.Equal` in `verifySignedToken` to prevent timing side-channels

### Validation
- `go test -v ./internal/validator/... ./internal/session/... ./internal/console/auth/...` — all pass
- `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./... && go vet ./...` — exit 0
- `npm --prefix web/captcha run build` — exit 0

---

## [fix] 2026-03-28 — Makefile: fix 4 issues found in third analysis

### Fixed
- `build-nosh`, `build-calibrate`: added missing named-binary build targets for `cmd/nosh` and `cmd/calibrate`
- `test-race`: added missing `$(CGO)` prefix — was inconsistent with `test` target
- `verify-pool`: added guard that errors with a clear message when `POOL_PATH` is unset
- `.gitignore`: replaced stale `/lsdc` entry with `/calibrate` to match actual build outputs; `clean-bin` already cleaned `calibrate`

---

## [fix] 2026-03-28 — Makefile: fix 3 issues found in second analysis

### Fixed
- `clean-testdata`: changed `rm -rf testdata` to only remove runtime-generated files (`admins.json`, `audit.log`) — all other testdata files are committed to git; wiping the directory left the working tree dirty with deleted tracked files
- `build`: added `build-server` and `build-producer` targets that produce named output binaries; `build` is now documented as a compile-check only; `clean-bin` now has matching producers
- `test-e2e`: added `/healthz` preflight check with a clear error message before invoking Playwright — previously failed silently with connection-refused on all tests if no server was running; added Makefile comment explaining the server prerequisite

---

## [fix] 2026-03-28 — Makefile: fix 5 issues found during analysis

### Fixed
- `frontend-console`: added `cp -r web/console/dist internal/console/dist` after build — vite outputs to `web/console/dist/` but Go embeds `internal/console/dist/`; without the copy, `make build` always embedded the stale committed version
- `clean-frontend`: now also removes `web/captcha/dist/`, `web/console/dist/`, and `web/captcha/playwright-report/` — all gitignored generated artifacts
- `test-e2e`: added `@test -d venv || $(MAKE) playwright-setup` guard — previously failed with a confusing npm error after `make clean`
- Removed unused `GOOS` and `GOARCH` variables — declared but never referenced

---

## [fix] 2026-03-28 — Makefile clean: add built binaries and testdata

### Fixed
- `Makefile`: `make clean` now also removes built binaries (`server`, `producer`, `lsdc`, `nosh`) via new `clean-bin` target, and `testdata/` via new `clean-testdata` target — both are gitignored generated artifacts that were incorrectly omitted from the initial clean definition

---

## [v1.0.8] 2026-03-28 — Makefile + project clean workflow

### Added
- `Makefile`: full build, test, frontend, Playwright E2E, Docker, and clean workflow
  - `make` / `make all` — deps + frontend + build
  - `make build` — `CGO_ENABLED=0 go build ./...`
  - `make test` / `make test-race` / `make lint` — Go test and vet
  - `make frontend` / `make deps` — npm ci + npm run build for both web packages
  - `make playwright-setup` — creates `venv/`, installs Playwright
  - `make test-e2e` — runs Playwright tests via venv (no manual activation needed)
  - `make docker` / `make deploy` — delegates to `scripts/deploy.sh`; accepts `REGISTRY` and `TAG` vars
  - `make clean` — Go caches, node_modules, test-results, venv
  - Granular targets: `make clean-go`, `make clean-frontend`, `make clean-playwright`

### Changed
- `README.md` Development section: replaced raw commands with `make` targets; added Playwright prerequisites and E2E instructions; added Makefile target reference table
- Version bumped to 1.0.8

### Validation
- `make build` — exit 0
- `make test` — all pass
- `make lint` — exit 0
- Tag: `v1.0.8`

---

## [v1.0.7] 2026-03-28 — Remove rect phase colors; finalize Mermaid style guide

### Changed
- All sequence diagram files: removed all remaining `rect rgb()` blocks and orphaned `%% rect rgb() requires Mermaid v8.6+` comments — `rect` blocks are not adaptive to dark/light mode and have compatibility issues with structural nesting
- `docs/mermaid-style.md`: full rewrite to reflect no-rect approach
  - Removed Rules 4 (rect usage), 5 (Note inside rect), 9 (loop inside rect)
  - Removed "Sequence diagram phase colors" section
  - Renumbered: old Rules 6→4, 7→5, 8→6 (7 mandatory rules → 7 rules total)
  - Rule 4 (no `%%{init}%%`): simplified and kept — dark/light mode adaptivity still applies
  - Added "Sequence diagram phase annotation" section: use `Note over` for phase labels; explains why `rect rgb()` is not used
- Version bumped to 1.0.7 across all version files

### Validation
- No code changes — docs-only
- Tag: `v1.0.7`

---

## [v1.0.6] 2026-03-28 — Mermaid diagram color rules + compatibility rules

### Changed
- `docs/mermaid-style.md`: added Rules 6–9 documenting compatibility issues discovered during this release cycle
  - Rule 6: no semicolons in message labels (Mermaid v11 treats `;` as statement terminator)
  - Rule 7: no angle brackets `<…>` in labels (eaten as HTML tags by renderer)
  - Rule 8: no parentheses in participant aliases (breaks older parsers)
  - Rule 9: never nest `loop`/`alt` inside `rect` block (unsupported by older renderers)
- `docs/mermaid-style.md`: updated all color examples in Rules 4, 5 and phase color table to mid-range values; fixed Rule 5 example to place `Note over` before rect (not inside)
- Version bumped to 1.0.6 across `web/captcha/package.json`, `web/captcha/package-lock.json`, `web/console/package.json`, `web/console/package-lock.json`, `docs/deploy.md`, `README.md`, `project-detail-spec.md`, `build-status.md`

### Validation
- No code changes — docs-only
- Tag: `v1.0.6`

---

## [fix] 2026-03-28 — Fix dangling end in SEQ-VAL-1

### Fixed
- `docs/diagrams/sequence-validation.md` SEQ-VAL-1: removed dangling `end` left behind when grey bookend rect was deleted; dedented the Stage 1 arrows that were still indented as if inside a rect block

### Validation
- No code changes — docs-only

---

## [fix] 2026-03-28 — Mid-range rect colors for dark/light mode compatibility

### Changed
- All 5 sequence diagram files (46 rect blocks total): replaced light-pastel `rect rgb()` colors with mid-range equivalents (~60% lightness) that remain visually distinct on both light and dark backgrounds
  - Amber: `rgb(255, 243, 205)` → `rgb(251, 191, 36)`
  - Blue: `rgb(219, 234, 254)` → `rgb(96, 165, 250)`
  - Green: `rgb(200, 245, 215)` → `rgb(74, 222, 128)`
  - Red: `rgb(255, 220, 200)` → `rgb(248, 113, 113)`
  - Grey: `rgb(240, 240, 240)` → `rgb(148, 163, 184)`
- `docs/mermaid-style.md`: updated sequence diagram phase color table to new values; added grey bookend entry; added note on mid-range lightness rationale

### Validation
- No code changes — docs-only

---

## [fix] 2026-03-28 — Adaptive dark/light mode arrows in all sequence diagrams

### Changed
- All 5 sequence diagram files (24 diagrams total): removed `%%{init: {'theme': 'default', 'themeVariables': {'background': '#ffffff', 'signalColor': '#555555', 'signalTextColor': '#333333'}}}%%` directive — forcing `theme: 'default'` locked all diagrams into light-mode-only rendering; without the directive, the renderer applies its own dark/light theme so arrow lines are automatically black in light mode and white in dark mode
- `docs/mermaid-style.md` Rule 4: updated to prohibit the `%%{init}%%` theme directive and document why

### Validation
- No code changes — docs-only

---

## [fix] 2026-03-28 — Fix semicolon parse errors in sequence-console.md SEQ-CON-1 and SEQ-CON-7

### Fixed
- `docs/diagrams/sequence-console.md` SEQ-CON-1: removed semicolons from `Set-Cookie` response label — Mermaid v11 treats `;` as a statement terminator, breaking the label into invalid fragments (confirmed "Syntax error in text" in v11.12.3)
- `docs/diagrams/sequence-console.md` SEQ-CON-7: same fix for `Set-Cookie: session=; Max-Age=0` label; replaced `;` separator with space

### Validation
- No code changes — docs-only

---

## [fix] 2026-03-28 — Fix Mermaid structural compatibility in sequence-console.md

### Fixed
- `docs/diagrams/sequence-console.md` SEQ-CON-1: moved `deactivate AH` to after `AH-->>AB:` — activation box must not close before the outgoing response arrow
- `docs/diagrams/sequence-console.md` SEQ-CON-3: removed `rect rgb()` wrapper around `loop` block — nesting a structural frame (`loop`) inside a background-color block (`rect`) is not supported by older renderers; removed now-orphaned `%% rect rgb()` comment
- `docs/diagrams/sequence-console.md` SEQ-CON-5: moved `activate CA` to before `CA->>AH: ValidateCookie` — activation must start when the handler begins processing, not after its first outgoing arrow
- `docs/diagrams/sequence-console.md` SEQ-CON-6: same `activate CA` placement fix as SEQ-CON-5

### Validation
- No code changes — docs-only

---

## [fix] 2026-03-28 — Fix Mermaid syntax errors in sequence-console.md

### Fixed
- `docs/diagrams/sequence-console.md`: replaced angle-bracket placeholders (`<signed>`, `<token>`, `<csrfToken>`, `<expired>`, `<valid>`) with square-bracket notation (`[signed]`, etc.) — angle brackets are interpreted as HTML tags by Mermaid renderers and silently drop the text
- `docs/diagrams/sequence-console.md`: renamed participant `SessionStore (console)` → `ConsoleSessionStore` in SEQ-CON-1 and SEQ-CON-7 — parentheses in participant aliases can break the Mermaid parser

### Validation
- No code changes — docs-only

---

## [fix] 2026-03-28 — Validator test API fix + sequence diagram bookend styling

### Fixed
- `internal/validator/validator_test.go`: updated `NewBehavioralScorer()` calls to `NewBehavioralScorer(DefaultWeights())` to match current API signature

### Changed
- `docs/diagrams/sequence-validation.md`: wrapped envelope sections (input message + Validate call + activate, and deactivate + result + metrics calls) in `rect rgb(240, 240, 240)` blocks in SEQ-VAL-1 through SEQ-VAL-6 for consistent visual grouping of non-phase bookends

### Validation
- `go test ./internal/validator/...` — exit 0
- `CGO_ENABLED=0 go build ./...` — exit 0

## [v1.0.5] 2026-03-27 — Mermaid design language codified

### Changed
- `docs/mermaid-style.md`: promoted color palette from table to full specification
  - Expanded palette table to include text (`color`) column and design rationale
  - Added copy-paste `classDef` boilerplate block for all 8 semantic classes
  - Added "Sequence diagram phase colors" section documenting 4 semantic `rect rgb()` values (amber/blue/green/red) with example
- Version bumped to 1.0.5 across `web/captcha/package.json`, `web/captcha/package-lock.json`, `web/console/package.json`, `web/console/package-lock.json`, `docs/deploy.md`, `README.md`, `project-detail-spec.md`, `build-status.md`

### Validation
- No code changes — docs-only; no gates to run
- Tag: `v1.0.5-mermaid-design-language`

## [v1.0.4] 2026-03-27 — Mermaid syntax compatibility upgrade

### Fixed
- `docs/diagrams/dataflow.md`: replaced `flowchart TD` with `graph TD` in all 4 diagrams (DFD-1 through DFD-4)
- `docs/diagrams/component.md`: replaced `subgraph id["Title"]` with `subgraph "Title"` in CD-2 (3 subgraphs)
- `docs/diagrams/interaction.md`: replaced `subgraph id["Title"]` with `subgraph "Title"` in ID-1 and ID-3 (5 subgraphs)

### Added
- `docs/mermaid-style.md`: Mermaid compatibility style guide documenting the two mandatory rules and all safe constructs
- `CLAUDE.md`: reference to `docs/mermaid-style.md` in Reference Docs table; hard constraint bullet for Mermaid rules

### Changed
- Version bumped to 1.0.4 across `web/captcha/package.json`, `web/captcha/package-lock.json`, `web/console/package.json`, `web/console/package-lock.json`, `docs/deploy.md`, `README.md`, `project-detail-spec.md`, `build-status.md`

### Validation
- `CGO_ENABLED=0 go build ./...` — exit 0

---

## [v1.0.3] 2026-03-27 — Docs audit + version bump

### Fixed
- `docs/architecture.md`: Docker image UID corrected 65532 → 65534 (nobody); matches `Dockerfile USER 65534:65534`
- `docs/console.md`: audit log path corrected from `${LSDC_POOL_PATH}/audit.log` to `${LSDC_DATA_PATH}/audit.log` (with fallback note)
- `project-detail-spec.md`: removed `cmd/lsdc/` from repo layout (deleted in v1.0.2); added `cmd/calibrate/`

### Changed
- Version bumped to 1.0.3 across `web/captcha/package.json`, `web/captcha/package-lock.json`, `web/console/package.json`, `web/console/package-lock.json`, `docs/deploy.md`, `README.md`, `project-detail-spec.md`, `build-status.md`

### Validation
- `CGO_ENABLED=0 go build ./...` — exit 0

---

## [issue-7-8-9] 2026-03-27 — Console/WebRTC Unit Tests + Remove cmd/lsdc Stub

### Added
- `internal/console/auth/handler.go`: exported `WithSession(ctx, *ConsoleSession) context.Context` helper for test context injection
- `internal/console/store/store_test.go`: 8 tests — CRUD, persistence, fail-count/lock/reset, concurrent writes with race detector
- `internal/console/audit/audit_test.go`: 6 tests — append, newest-first ordering, limit, ring buffer overflow (1100 entries), file persistence
- `internal/console/ws/ws_test.go`: 5 tests — no-clients, deliver to single client, multi-client broadcast, unauthenticated 401, slow-client non-blocking
- `internal/console/api/api_test.go`: 22 tests via TestMain shared env — dashboard, config GET/PUT with validation, metrics, pool, sessions, audit-log pagination, admin CRUD, role enforcement (superadmin vs admin → 403)
- `internal/webrtc/ratelimit_test.go`: 5 tests — allow up to limit, window expiry, per-key isolation, zero limit, concurrent race
- `internal/webrtc/server_test.go`: 7 tests — wrong method, empty body, malformed JSON, missing SDP, rate-limited (3 IPs), per-IP isolation, OverrideRTT set/reset

### Removed
- `cmd/lsdc/main.go` and directory — unimplemented stub that exited with "not yet implemented"; not referenced by Dockerfile, docker-compose, or Kubernetes manifests

### Changed
- `docs/architecture.md`: binary table corrected — `cmd/lsdc` → `cmd/server`; Docker image contents `lsdc` → `server`
- `docs/diagrams/component.md`: `cmd_lsdc` node renamed to `cmd_server` throughout
- `project-detail-spec.md`: removed `cmd/lsdc` entry from entry points table

### Validation
- Gates run: `CGO_ENABLED=0 go build ./...` — exit 0
- `CGO_ENABLED=0 go test -race ./internal/console/store/ ./internal/console/audit/ ./internal/console/ws/ ./internal/webrtc/ ./internal/console/api/` — all pass

---

## [v1.0.2] 2026-03-27 -- v1.0.2 release
### Changed
- Version bumped to 1.0.2 across all package manifests and documentation
- `web/captcha/package.json`, `web/captcha/package-lock.json`: 1.0.1 → 1.0.2
- `web/console/package.json`, `web/console/package-lock.json`: 1.0.1 → 1.0.2
- `docs/deploy.md`: TAG and docker tag examples updated to v1.0.2
- `README.md`: deploy script example tag updated to v1.0.2
- `project-detail-spec.md`: version header and footer updated to v1.0.2
- `build-status.md`: v1.0.2 row added

---

## [docs-sync] 2026-03-27 -- Sync docs/interfaces.md with v1.0.1 codebase
### Fixed
- `Config` struct: added `DataPath`, `DCMsgRateLimit`, and four `BehavioralWeight*` fields
- `NewHotColdPool` signature: `(hot NaluPool, cfg *Config) (HotColdPool, error)` → `(hot *NaluPool) *HotColdPool`
- `pool.Load` return type: `NaluPool` → `*NaluPool`
- `internal/validate` section: replaced stale `NewValidator(...)` with correct `New(cfg, pool, nonces, m)` signature; added `BehavioralWeights` struct, `DefaultWeights()`, and `NewBehavioralScorer(w BehavioralWeights)`
- `MetricsSnapshot`: renamed from `Snapshot`; added `TotalSessions`, `FailRate`, `EscalateRate`, `FraudScoreP50/P95/P99`, `PoolAge`, `Uptime`; removed non-existent `ValidationsPerSec`
- `NewCollector` return type: `Collector` → `*MetricsCollector`
- `AdminStore` comment: "SQLite" → "JSON file (admins.json)"
- `AdminUser` struct: added missing `Disabled bool` field
- WebSocket `metrics` message fields updated to match `MetricsSnapshot`
- `MetricsSnapshot` JSON example updated to match actual fields
- `lsdc.yaml` section: added `dc_msg_rate_limit` and four `behavioral_weight_*` fields

---

## [v1.0.1-calibrate] 2026-03-27 -- Behavioral scorer calibration infrastructure
### Added
- `internal/validator/behavioral.go`: `BehavioralWeights` struct and `DefaultWeights()` factory; `NewBehavioralScorer` now accepts weights instead of using hardcoded literals
- `internal/config/config.go`: `BehavioralWeightCurvature/Fitts/Accel/Pause` fields (YAML keys `behavioral_weight_*`), defaulting to `DefaultWeights()` values
- `testdata/behavioral/human_corpus.jsonl`: 60 synthetic human-like sample sets (6 archetypes × 10 seeds)
- `testdata/behavioral/bot_corpus.jsonl`: 60 synthetic bot-like sample sets (6 archetypes × 10 seeds)
- `cmd/calibrate/gen/main.go`: deterministic corpus generator (`go run ./cmd/calibrate/gen`)
- `cmd/calibrate/main.go`: evaluation CLI — AUC, confusion matrix, separation; `--optimize` grid-searches optimal weights and outputs YAML snippet
- `internal/validator/behavioral_test.go`: `TestBehavioralScorer_CorpusAUC` — asserts AUC ≥ 0.72 and separation ≥ 0.15
### Validation
- `CGO_ENABLED=0 go test -short ./...` — all pass
- `go test -v -run TestBehavioralScorer_CorpusAUC ./internal/validator/` — AUC=0.7700 PASS
- `go run ./cmd/calibrate` — AUC=0.77 default; `--optimize` best AUC=0.89

---

## [v1.0.1-e2e] 2026-03-27 -- Playwright E2E tests for JS captcha client
### Added
- `web/captcha/e2e/fixture.html`: minimal test page that calls `solveCaptcha()` and exposes `#status` / `#result` DOM signals for Playwright assertions
- `web/captcha/e2e/captcha.spec.ts`: three Playwright specs — canvas render, status transition to `connecting`, full click-to-VerifyResult flow with structural field assertion
- `web/captcha/playwright.config.ts`: Chromium-only config; reads `E2E_BASE_URL` from env; no webServer block (Go harness owns the server)
- `cmd/server/e2e_test.go`: Go E2E harness (`//go:build e2e`) that starts a real `httptest.Server` serving `/offer`, `/captcha/`, and `/`, then invokes `npx playwright test` with `E2E_BASE_URL` set
### Changed
- `web/captcha/package.json`: added `@playwright/test ^1.43.0` devDependency and `test:e2e` script
- `.gitignore`: added `web/captcha/playwright-report/` and `web/captcha/test-results/`
- `docs/testing.md`: added E2E category, prerequisites, command, and CI gate entry
### Validation
- Prerequisites: `cd web/captcha && npm install && npx playwright install chromium && npm run build`
- Gate: `CGO_ENABLED=0 go test -tags e2e -timeout 120s -run TestE2E_CaptchaClient ./cmd/server/`

---

## [v1.0.1-rtt-tests] 2026-03-27 -- RTT compensation integration tests
### Added
- `internal/validator/validator_test.go`: `TestValidate_RTTCompensation_PassesAllStages` — full 7-stage pipeline with RTT=200ms; confirms rttFrames=1 compensation flows through stages 3-7 without a stage-4 fail
- `cmd/server/server_test.go`: `TestIntegration_RTTCompensation` — injects synthetic RTT=200ms via `srv.OverrideRTT(200)`; sends `reportedFrame=5`, expects `expectedFrame=6`, delta=1 ≤ tolerance(2) → asserts no stage-4 reason in result
- `cmd/server/server_test.go`: `TestIntegration_RTTCompensation_TooHighRTTFails` — injects RTT=600ms; delta=3 > tolerance(2) → asserts `reason="frame_delta_3_exceeds_tolerance_2"`
- `rttTestSetup` helper + `sendVerifyDirect` — verify is sent from the test goroutine (not from within pion's `OnMessage` dispatcher) to avoid deadlocking the SCTP send path
### Changed
- `internal/webrtc/server.go`: `Server` gains `testRTT atomic.Int64` field and `OverrideRTT(ms int64)` method for deterministic RTT injection in integration tests
- `internal/webrtc/server.go`: `handleVerify` signature changed from `rttMs *atomic.Int64` to `rttMs int64`; caller resolves the effective RTT (RTCP or override) before the call
### Validation
- `go clean -testcache && CGO_ENABLED=0 go test -short ./...` — all packages pass
- `CGO_ENABLED=0 go test ./cmd/server/... -run TestIntegration_RTTCompensation` — 2 new tests PASS
- `CGO_ENABLED=0 go test ./internal/validator/... -run TestValidate_RTTCompensation` — PASS

---

## [v1.0.1-tests] 2026-03-25 -- Test coverage for v1.0.1 issues
### Added
- `internal/config/config_test.go`: 6 new tests covering `DataPath` default/env/YAML override and `DCMsgRateLimit` default, hot-reload, and invalid-value rejection
- `cmd/producer/main_test.go`: new test file with `TestPipelinedProducer_Output` (pool validity via `pool.Load`) and `TestPipelinedProducer_DeterministicSeed` (byte-for-byte identical output for same seed)
- `cmd/server/server_test.go`: `TestDCMsgRateLimit` and `TestDCMsgRateLimit_MetricsRecorded` integration tests; `DCMsgRateLimit: 3` added to `testConfig`
- `internal/metrics/metrics.go`: `TotalFailed() int64` accessor for test assertions
### Changed
- `cmd/producer/main.go`: extracted `generate(outDir, n, seed)` function from `main()` to enable direct unit testing without `os/exec`
- `cmd/server/server_test.go`: `buildServer` now returns `(*Server, *HotColdPool, *MetricsCollector)` for metrics assertions in new tests
### Validation
- `CGO_ENABLED=0 go test -short ./...` — all packages pass
- `CGO_ENABLED=0 go test ./cmd/producer/...` — 2 new tests PASS (ffmpeg required)
- `CGO_ENABLED=0 go test ./cmd/server/... -run TestDCMsgRateLimit` — 2 new tests PASS

---

## [v1.0.1] 2026-03-25 -- Post-release fixes
### Changed
- `config`: added `DataPath` / `LSDC_DATA_PATH` — separates admin state files (`admins.json`, `audit.log`) from the NALU pool directory, allowing the pool volume to be mounted read-only
- `cmd/server`: `admins.json` and `audit.log` now written to `cfg.DataPath`; `os.MkdirAll` ensures the directory exists on first run
- `cmd/producer`: replaced three-phase batch (render all → encode all → write) with a pipelined render→encode design; bounded 32-frame channel keeps peak RAM at ~9 MB regardless of frame count
- `internal/webrtc`: added per-session DataChannel message rate limit (`dc_msg_rate_limit`, default 10/min); excess closes the channel and records a `ValidationFail`
### Added
- `deploy/k8s/data-pvc.yaml` — 100Mi ReadWriteOnce PVC for admin state
- `LSDC_DATA_PATH` env var documented in `CLAUDE.md`, `README.md`, `docs/deploy.md`, `docs/architecture.md`
- `dc_msg_rate_limit` tuning key in `deploy/lsdc.yaml` and config reference
### Validation
- `CGO_ENABLED=0 go build ./...` — exit 0
- Tag: `v1.0.1`

---

## [step-12] 2026-03-25 -- Docker & Kubernetes
### Added
- `Dockerfile` — multi-stage: captcha-builder, console-builder, go-builder, producer (alpine+ffmpeg), server (distroless/static:nonroot)
- `.dockerignore` — excludes node_modules, dist, pool data, Go binaries from build context
- `deploy/docker-compose.yml` — producer + server with shared pool volume; producer runs first
- `deploy/k8s/namespace.yaml` — lsdc namespace
- `deploy/k8s/pool-pvc.yaml` — 1Gi ReadWriteOnce PVC for pool data
- `deploy/k8s/configmap.yaml` — non-secret server configuration
- `deploy/k8s/secret.yaml` — console secret and admin seed credentials
- `deploy/k8s/pool-job.yaml` — batch job to generate NALU pool via lsdc-producer
- `deploy/k8s/server-deployment.yaml` — server deployment (non-root, liveness/readiness probes)
- `deploy/k8s/server-service.yaml` — ClusterIP service on port 8099
- `deploy/k8s/server-hpa.yaml` — HPA, 1–5 replicas, 70% CPU target
- `scripts/deploy.sh` — build, optional push, ordered kubectl apply with rollout wait
- `docs/deploy.md` — deployment guide: prerequisites, first-time deploy, rolling update, pool regen, rollback, env reference
### Validation
- Gates run: G12-1 .. G12-11 — all exit 0
- Tag: `step-12-deploy-complete`, `v1.0.0`

---

## [step-11] 2026-03-25 -- React Admin Console Frontend
### Added
- `web/console/src/` — React 18 + TypeScript SPA: App, Layout, 7 pages
- `web/console/src/pages/`: Login, Dashboard, Sessions, Pool, Config, AuditLog, Admins
- `web/console/src/store.ts`: Zustand store (auth, live metrics ring buffer, WS state)
- `web/console/src/api.ts`: typed REST client for all console API endpoints
- `web/console/src/ws.ts`: WebSocket client with exponential back-off reconnection
- `web/console/src/components/Layout.tsx`: sidebar nav, logout, WS status indicator
- `web/console/tsconfig.json`, `vite.config.ts`, `tailwind.config.js`, `postcss.config.js`
- `internal/console/embed.go`: embeds `internal/console/dist/` via `embed.FS`
- `internal/console/dist/`: pre-built SPA assets committed for Go embed
- `cmd/server/main.go`: `/console/` handler serving SPA with SPA-routing fallback
### Validation
- Gates run: G11-1 .. G11-7 — all exit 0
- Tag: `step-11-console-frontend-complete`

---

## [step-10] 2026-03-25 -- Admin Console Backend
### Added
- `internal/console/store/store.go`: in-memory + JSON-persisted AdminStore (create, get, list, disable, fail-count, lockout, reset)
- `internal/console/audit/audit.go`: append-only AuditLog — JSON Lines file + in-memory ring buffer (1000 entries)
- `internal/console/auth/handler.go`: HMAC-SHA256 signed session cookie, CSRF double-submit cookie, bcrypt verify (cost ≥ 12), 5-attempt lockout (15 min), login/logout/middleware/RequireRole
- `internal/console/auth/handler_test.go`: TestBcryptCost, TestBcryptCostEnv, TestBcryptCostMinimum
- `internal/console/ws/ws.go`: WebSocket Broadcaster, goroutine-safe fan-out, drop-on-full, ping/pong heartbeat
- `internal/console/api/api.go`: all /console/api/* REST handlers — dashboard, sessions, metrics, pool, config, audit-log, admins
- `cmd/server/main.go`: seeded admin from LSDC_ADMIN_SEED_USER/PASS, wired auth + WS broadcaster + console API, 1s metrics broadcast goroutine
### Validation
- Gates run: G10-1 .. G10-10 — all exit 0
- Tag: `step-10-console-backend-complete`

---

## [step-9] 2026-03-25 -- WebRTC Server, Frame Pushing, DataChannel Validation, Captcha Client
### Added
- `internal/webrtc/server.go`: WebRTC server with `POST /offer` handler, per-session frame-push goroutine (10 FPS), RTCP-based RTT measurement via `NtpNow32()`
- `internal/webrtc/types.go`: wire types `SessionMeta`, `VerifyMessage`, `VerifyResult`, `BehavioralSample`
- `internal/webrtc/ratelimit.go`: per-IP sliding-window rate limiter (10 req/min)
- `web/captcha/src/index.ts`: TypeScript CAPTCHA client exporting `solveCaptcha(element, offerURL)`
- `web/captcha/tsconfig.json`, `web/captcha/vite.config.ts`: build configuration
- `cmd/server/server_test.go`: integration tests with pion as both client and server
### Fixed
- `NtpNow32`: corrected fractional-seconds calculation (`frac>>16` was always 0)
- Integration tests: client offer must include `m=application` (via `CreateDataChannel("probe")`) for server-initiated DataChannel SCTP negotiation
### Validation
- Gates run: G9-1 .. G9-10 -- all exit 0
- Tag: `step-9-server-complete`

---

## [step-8] 2026-03-25 -- Validation Engine & Behavioral Scorer
### Added
- `internal/validator/validator.go`: 7-stage pipeline (nonce→epoch→frame-map→tolerance→
  spatial→behavioral→decision); ValidateRequest/ValidateResult/BehavioralSample types;
  NonceConsumer/PoolReader interfaces; HMAC-SHA256 signed pass token; MUST NOT import session
- `internal/validator/behavioral.go`: BehavioralScorer with curvature entropy,
  Fitts's Law deviation, acceleration CV analysis, post-click pause detection
- `internal/validator/validator_test.go`: pipeline stage tests including TestFrameTolerance
  (±2 frame window with RTT 0/200/400/600/1000ms)
- `internal/validator/behavioral_test.go`: scorer tests including HumanVsBot comparison
### Validation
- Gates run: G8-1 .. G8-6 — all exit 0
- Tag: `step-8-validator-complete`

---

## [step-7] 2026-03-25 -- Metrics Collector
### Added
- `internal/metrics/metrics.go`: leaf-node MetricsCollector (no internal/ imports);
  atomic counters for sessions/validations; circular fraud-score buffer (1024 entries)
  for P50/P95/P99 percentiles; RecordValidation, RecordSession, RecordPoolSwap, Snapshot
- `internal/metrics/metrics_test.go`: 11 tests covering rates, percentiles, pool epoch,
  uptime, timestamp, concurrent access, and circular buffer wrap
### Validation
- Gates run: G7-1 .. G7-4 — all exit 0
- Tag: `step-7-metrics-complete`

---

## [step-6] 2026-03-25 -- Session Manager & Nonce Store
### Added
- `internal/session/session.go`: Session struct (PoolEpoch, Nonce, State, TTL fields),
  SessionState constants, crypto-random ID (UUID v4) and nonce generators
- `internal/session/store.go`: thread-safe Store with background reaper goroutine;
  Create stamps PoolEpoch and returns a deadline-bound context cancelled on expiry/termination
- `internal/session/nonce.go`: Nonces — TTL-bound single-use nonce store; Consume atomically
  invalidates the nonce (returns ErrNonceInvalid on replay, expiry, or unknown nonce)
- `internal/session/session_test.go`: 14 tests covering epoch stamping, context expiry,
  replay protection (count=1000), concurrency, and capacity limits
### Validation
- Gates run: G6-1 .. G6-5 — all exit 0
- Tag: `step-6-session-complete`

---

## [step-5] 2026-03-25 -- Renderer & Offline Producer
### Added
- `internal/renderer/renderer.go`: 320×240 RGBA frame renderer with ring geometry,
  2-octave 3D Perlin noise (no sinusoidal functions), pulse colour (L*=85, a*=25, b*=-20;
  DeltaL*≈75 ≥30 ✓, DeltaC*≈32 ≥15 ✓), decoy colour (L*=22; DeltaL*≈12 <15 ✓)
- `internal/renderer/renderer_test.go`: 8 unit tests covering dimensions, alpha,
  DeltaL*/DeltaC* constraints, angle range, and noise range/variability
- `internal/encoder/encoder.go`: ffmpeg wrapper (os/exec, CGO_ENABLED=0) with
  `EncodeFrames`, `EncodeStream`, and `SplitAnnexB` for Annex-B parsing
- `internal/encoder/encoder_test.go`: 5 unit tests
- `cmd/producer/main.go`: full offline pipeline (render → encode → write pool.h264 + pool.idx)
- `scripts/verify-pool/main.go`: CRC32 and pulse DeltaL* constraint verifier
- `testdata/pool/`: 360-frame test pool (pool.h264 + pool.idx)
- `testdata/pool/.gitignore`: allows .h264/.idx in testdata
### Changed
- Removed `internal/render/doc.go` and `internal/encode/doc.go` stubs (replaced by
  `internal/renderer` and `internal/encoder`)
### Validation
- Gates run: G5-1 .. G5-7 — all exit 0
- Tag: `step-5-producer-complete`

---

## [step-1] 2026-03-24 -- Project Scaffold
### Added
- `go.mod` -- module github.com/lsdc/lsdc, go 1.22
- `cmd/lsdc/main.go`, `cmd/producer/main.go` -- stub binaries
- `internal/*/doc.go` -- package declaration stubs for all 15 internal packages
- `web/captcha/package.json` -- TypeScript + Vite CAPTCHA client scaffold
- `web/console/package.json` -- React 18 + Vite + shadcn/ui + Tailwind + Recharts console scaffold
- `.gitignore` -- excludes `.h264`, `.idx`, `web/*/dist/`, node_modules
- `testdata/pool/` -- empty directory for test pool files
### Validation
- Gates run: G1-1 through G1-6 -- all exit 0
- Tag: `step-1-scaffold-complete`

---

## [step-4] 2026-03-24 -- NALU Pool: Index, Reader, Hot/Cold Swap
### Added
- `internal/pool/index.go` -- 24-byte IndexRecord (ByteOffset uint64,
  NaluLength uint32, LuminanceDelta float32, CRC32 uint32, Reserved uint32);
  compile-time size assert; WriteIndex / ReadIndex (little-endian binary)
- `internal/pool/pool.go` -- NaluPool: mmap Load, CRC32 verify on load and
  every Read, zero-copy sub-slice return; ErrCRCMismatch / ErrFrameOutOfRange
- `internal/pool/hotcold.go` -- HotColdPool: atomic pointer swap under
  RWMutex, epoch uint64 (atomic), Acquire/release pattern, background
  swapper goroutine, safe munmap after all readers drain
- `cmd/server/main.go` -- integrate pool load; SetReady(true) on success
### Validation
- Gates run: G4-1 (14 tests), G4-2 (race -count=10), G4-3 (vet), G4-4 (linux build) -- all exit 0
- Tag: `step-4-pool-complete`

---

## [step-3] 2026-03-24 -- CIELAB Color Utilities
### Added
- `internal/color/cielab.go` -- RGBToLab, ToLAB, LabToRGB (gamut clamp),
  DeltaL (L* difference), DeltaC (chroma difference), PulseColor (L* ramp);
  full sRGB ↔ CIELAB ↔ XYZ D65 conversion pipeline, no RGB-only comparisons
- `internal/color/cielab_test.go` -- table-driven tests: known values (black,
  white, red, blue, mid-gray), round-trip (8 colors ±2 channel), gamut clamp,
  DeltaL symmetry, PulseColor DeltaL* >= 30 assertion, monotonicity
### Validation
- Gates run: G3-1 (all tests pass), G3-2 (race -count=3) -- all exit 0
- Tag: `step-3-color-complete`

---

## [step-2] 2026-03-24 -- Config Loader and Health Endpoints
### Added
- `internal/config/config.go` -- env + YAML loader; rejects startup if
  LSDC_CONSOLE_SECRET absent or < 32 bytes; HotReload; Snapshot (redacts secret)
- `internal/config/config_test.go` -- 10 unit tests (secret validation, defaults,
  env override, YAML loading, hot reload, snapshot redaction)
- `internal/health/health.go` -- /healthz (always 200) and /readyz (503 until ready)
- `cmd/server/main.go` -- server entry point; --pool and --dev flags; graceful shutdown
- `deploy/lsdc.yaml` -- annotated default config file
### Validation
- Gates run: G2-1 through G2-6 -- all exit 0
- Tag: `step-2-config-complete`

---

## [step-0.10] 2026-03-24 -- Interface Design + testing.md -- Phase 0 Complete
### Added
- `docs/interfaces.md` -- full interface contract: all Go interfaces for 13
  packages, CAPTCHA + console HTTP APIs (18 endpoints), WebSocket message
  types, DataChannel wire formats, IndexRecord 24-byte binary layout, lsdc.yaml
  config schema, 5 admin data models, ValidateRequest struct
- `docs/testing.md` -- test categories (unit/integration/race/fuzz), commands,
  testdata generation, per-package coverage targets, CI gate sequence
### Validation
- Gates run: G0.10-1 through G0.10-7 -- all exit 0
- Tags: `step-0.10-interfaces-complete`, `phase-0-design-complete`

---

## [step-0.9] 2026-03-24 -- Sequence: k8s Deployment
### Added
- `docs/diagrams/sequence-k8s.md` -- 3 sequence diagrams: first-time
  deployment (namespace → PVC → producer Job → server pods → readyz → HPA),
  rolling update (new image → graceful SIGTERM drain → old pod terminates),
  pool regeneration (producer re-run → admin swap trigger → epoch broadcast)
### Validation
- Gates run: G0.9-1, G0.9-2, G0.9-3 -- all exit 0
- Tag: `step-0.9-k8s-seq-complete`

---

## [step-0.8] 2026-03-24 -- Sequence: Admin Console Flows + console.md
### Added
- `docs/diagrams/sequence-console.md` -- 7 sequence diagrams: login, failed
  login + lockout, WebSocket live metrics, force-terminate session, live config
  edit, create admin account, session expiry + logout
- `docs/console.md` -- full console reference: auth design, CSRF, bcrypt,
  lockout policy, WebSocket protocol, API table, React frontend architecture,
  audit log format and retention
### Validation
- Gates run: G0.8-1, G0.8-2, G0.8-3, G0.8-4 -- all exit 0
- Tag: `step-0.8-console-seq-complete`

---

## [step-0.7] 2026-03-24 -- Sequence: Pool Swap Lifecycle
### Added
- `docs/diagrams/sequence-pool-swap.md` -- 4 sequence diagrams: normal scheduled
  swap, swap with active sessions (drain timeout + force-drain), admin-console-
  triggered manual swap, server startup pool load
### Validation
- Gates run: G0.7-1, G0.7-2, G0.7-3 -- all exit 0
- Tag: `step-0.7-poolswap-seq-complete`

---

## [step-0.6] 2026-03-24 -- Sequence: Validation Pipeline
### Added
- `docs/diagrams/sequence-validation.md` -- 7 sequence diagrams: happy path
  (all 7 stages), nonce replay, stale epoch, frame out of tolerance, wrong
  position, high fraud score escalation, MetricsCollector observation
### Validation
- Gates run: G0.6-1, G0.6-2, G0.6-3 -- all exit 0
- Tag: `step-0.6-validation-seq-complete`

---

## [step-0.5] 2026-03-24 -- Sequence: Session Lifecycle
### Added
- `docs/diagrams/sequence-session.md` -- 3 sequence diagrams: happy-path
  establishment, rate-limit rejection, timeout teardown; timing annotation
  table (ICE 5s, DC-open 3s, max-session 30s, force-terminate 35s)
### Validation
- Gates run: G0.5-1 through G0.5-4 -- all exit 0
- Tag: `step-0.5-session-seq-complete`

---

## [step-0.4] 2026-03-24 -- Interaction Diagram
### Added
- `docs/diagrams/interaction.md` -- 3 Mermaid interaction diagrams (CAPTCHA
  runtime, console runtime, cross-subsystem); 5 cross-component invariants;
  error propagation table for all 15 components
### Validation
- Gates run: G0.4-1 through G0.4-5 -- all exit 0
- Tag: `step-0.4-interaction-complete`

---

## [step-0.3] 2026-03-24 -- Component Diagram
### Added
- `docs/diagrams/component.md` -- 3 Mermaid diagrams: package import graph,
  deployment component map (producer vs server binary + Docker boundaries),
  k8s resource topology; plus written dependency rules (console isolation,
  validator/session separation, metrics as leaf node)
### Validation
- Gates run: G0.3-1 through G0.3-8 -- all exit 0
- Tag: `step-0.3-component-complete`

---

## [step-0.2] 2026-03-24 -- Data Flow Diagram
### Added
- `docs/diagrams/dataflow.md` -- 4 Mermaid DFDs (offline producer, online
  CAPTCHA pipeline, pool lifecycle, admin console) + full data shapes table
  for every arrow in all diagrams
### Validation
- Gates run: G0.2-1, G0.2-2, G0.2-3, G0.2-4 -- all exit 0
- Tag: `step-0.2-dataflow-complete`

---

## [step-0.1] 2026-03-24 -- Architecture Specification
### Added
- `docs/architecture.md` -- full architecture spec: 21 components, deployment
  units, concurrency model (goroutine table), memory model (mmap/hot-cold swap)
### Validation
- Gates run: G0.1-1, G0.1-2, G0.1-3 -- all exit 0
- Tag: `step-0.1-architecture-complete`

---

## [Unreleased]

---

<!-- ENTRY TEMPLATE ----------------------------------------------------------------
## [step-N.M] YYYY-MM-DD -- <Step Name>
### Added
- ...
### Changed
- ...
### Fixed
- ...
### Validation
- Gates run: GN-1, GN-2, ... GN-K
- All exit codes: 0
- Tag pushed: `step-0.M-name-complete` (Phase 0) or `step-N-name-complete` (Phase 1-12)
-------------------------------------------------------------------------------- -->

---

## [init] -- Project created
### Added
- `CLAUDE.md` -- project instructions and constraints
- `BUILD_PLAN.md` -- gated step sequence (Phase 0 design + Steps 1-12)
- `CHANGELOG.md` -- this file
- `build-status.md` -- step tracker
### Validation
- N/A -- pre-implementation
