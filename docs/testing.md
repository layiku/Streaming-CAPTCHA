# LSDC Testing Guide

> **Language:** **English** | [简体中文](zh-CN/testing.md)

---

## Test Categories

### Unit tests

Fast, in-process tests with no external dependencies. Each package is tested in
isolation. Interfaces are satisfied by lightweight fakes (not mocks) defined in
`*_test.go` files alongside production code.

Location: `*_test.go` in every `internal/` package.

### Integration tests

Tests that exercise multiple components together, including real file I/O and
real pool loading. Integration tests use a small pre-generated `testdata/pool`
directory instead of production pool files.

Location: `internal/**/integration_test.go` (build tag `//go:build integration`).

### Race tests

The standard unit and integration suites are run with `-race` to detect data
races in concurrent paths (HotColdPool swap, SessionStore, MetricsCollector,
WSBroadcaster fan-out).

### Fuzz tests

Fuzz targets for the binary parser (`IndexRecord` decode), the config loader,
and the DataChannel message parser. Go 1.22+ native fuzzing.

Location: `internal/**/fuzz_test.go` (function prefix `FuzzXxx`).

### E2E tests (Playwright)

Browser-level tests that load the real `lsdc-captcha.mjs` bundle in headless
Chromium and exercise the full `solveCaptcha()` flow — WebRTC offer/answer,
DataChannel challenge handshake, behavioral input, and VerifyResult structure.

Location: `web/captcha/e2e/captcha.spec.ts` (Playwright spec).
Go harness: `cmd/server/e2e_test.go` (build tag `e2e`).

**Prerequisites (run once per machine):**

```bash
cd web/captcha
npm install
npx playwright install chromium
npm run build   # produces dist/lsdc-captcha.mjs
```

---

## Test Commands

```bash
# E2E tests (Playwright — requires prerequisites above)
CGO_ENABLED=0 go test -tags e2e -timeout 120s \
  -run TestE2E_CaptchaClient ./cmd/server/

# Unit tests (all packages)
go test ./...

# Unit tests with race detector
go test -race ./...

# Integration tests
go test -tags integration -race ./...

# Fuzz: IndexRecord parser (run for 30s)
go test -fuzz=FuzzIndexRecord -fuzztime=30s ./internal/pool/

# Fuzz: config loader
go test -fuzz=FuzzConfigLoad -fuzztime=30s ./internal/config/

# Fuzz: DataChannel message parser
go test -fuzz=FuzzDataChannelParse -fuzztime=30s ./internal/webrtc/

# Coverage report (HTML)
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out -o coverage.html

# Coverage summary per package
go test -coverprofile=coverage.out ./... && \
  go tool cover -func=coverage.out | grep -v "^total" | sort -k3 -n
```

---

## Test Data

### `testdata/pool`

A small pre-generated pool used by integration and unit tests. It contains
exactly 30 frames (≈3 seconds at 10 FPS), generated with seed `0xDEADBEEF`
and default noise parameters.

**Generation** (run once, output committed to repository):

```bash
go run ./cmd/producer \
  --out    testdata/pool \
  --seed   0xDEADBEEF \
  --frames 30 \
  --octaves 4 \
  --persistence 0.5
```

The resulting `.h264` and `.idx` files are committed. `.h264` and `.idx` files
are excluded from the production `.gitignore` but explicitly included for
`testdata/pool` via a `testdata/pool/.gitkeep` override.

**Usage in tests**:

```go
pool, err := pool.Load("../../testdata/pool")
require.NoError(t, err)
defer pool.Close()
```

### Fake implementations

Each package that depends on an interface provides a `fake_*.go` file in its
test package with a minimal in-memory implementation:

| Interface | Fake | Location |
|---|---|---|
| `NaluPool` | `FakeNaluPool` | `internal/pool/fake_pool_test.go` |
| `SessionStore` | `FakeSessionStore` | `internal/session/fake_store_test.go` |
| `NonceStore` | `FakeNonceStore` | `internal/session/fake_nonce_test.go` |
| `Validator` | `FakeValidator` | `internal/validate/fake_validator_test.go` |
| `MetricsCollector` | `FakeCollector` | `internal/metrics/fake_collector_test.go` |
| `AdminStore` | `FakeAdminStore` | `internal/console/store/fake_store_test.go` |
| `AuditLog` | `FakeAuditLog` | `internal/console/audit/fake_log_test.go` |

---

## Coverage Targets

Minimum line coverage required for CI to pass:

| Package | Minimum |
|---|---|
| `internal/color` | 95% |
| `internal/config` | 90% |
| `internal/pool` | 90% |
| `internal/renderer` | 85% |
| `internal/encoder` | 80% |
| `internal/session` | 90% |
| `internal/validate` | 95% |
| `internal/metrics` | 85% |
| `internal/webrtc` | 75% |
| `internal/health` | 90% |
| `internal/console/auth` | 90% |
| `internal/console/api` | 85% |
| `internal/console/ws` | 80% |
| `internal/console/store` | 90% |
| `internal/console/audit` | 90% |

Coverage is measured with `-race` enabled. The CI gate command:

```bash
go test -race -coverprofile=coverage.out ./... && \
  go tool cover -func=coverage.out | awk '
    /^total:/ { next }
    {
      pkg=$1; pct=$3+0
      if (pct < min[pkg]+0) { print "COVERAGE FAIL: " pkg " " pct "% < " min[pkg] "%" }
    }
  '
```

---

## CI Integration

Tests run in GitHub Actions on every push and pull request.

### CI pipeline gates (in order)

| Gate | Command | Must pass |
|---|---|---|
| Build | `CGO_ENABLED=0 go build ./...` | Yes |
| Vet | `go vet ./...` | Yes |
| Unit + race | `go test -race ./...` | Yes |
| Integration + race | `go test -tags integration -race ./...` | Yes |
| Coverage check | per-package minimums (see above) | Yes |
| Fuzz smoke | `go test -fuzz=Fuzz... -fuzztime=10s` (each target) | Yes |
| E2E (Playwright) | `go test -tags e2e -timeout 120s -run TestE2E_CaptchaClient ./cmd/server/` | Yes (requires npm prerequisites) |

### Key CI constraints

- `CGO_ENABLED=0` is set for all build and test steps; any import that
  requires CGO will fail the build gate.
- The `testdata/pool` directory is present in the repository and requires no
  generation step in CI.
- No network access is required for any test; WebRTC integration tests use
  `LSDC_DEV=true` (localhost-only ICE, no TURN).
- The race detector is enabled on every test run; a race failure fails CI
  regardless of test pass/fail status.

### Running the full CI suite locally

```bash
CGO_ENABLED=0 go build ./... && \
go vet ./... && \
go test -race ./... && \
go test -tags integration -race ./...
```
