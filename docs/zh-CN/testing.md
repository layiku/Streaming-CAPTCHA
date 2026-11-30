# LSDC 测试指南

> **语言：** [English](../testing.md) | **简体中文**

---

## 测试分类

### 单元测试

快速、进程内执行且无外部依赖的测试。每个包均独立测试。接口由定义在生产代码同级 `*_test.go` 文件中的轻量级伪实现（fake，而非 mock）满足。

位置：每个 `internal/` 包下的 `*_test.go`。

### 集成测试

联合验证多个组件的测试，包含真实文件 I/O 和真实池加载。集成测试使用小型预生成目录 `testdata/pool`，而非生产池文件。

位置：`internal/**/integration_test.go`（构建标签 `//go:build integration`）。

### 竞态测试

使用 `-race` 参数运行标准单元测试与集成测试套件，以检测并发路径中的数据竞争（HotColdPool 切换、SessionStore、MetricsCollector、WSBroadcaster 扇出）。

### 模糊测试（Fuzz）

针对二进制解析器（`IndexRecord` 解码）、配置加载器和 DataChannel 消息解析器的模糊测试目标。基于 Go 1.22+ 原生模糊测试能力。

位置：`internal/**/fuzz_test.go`（函数前缀 `FuzzXxx`）。

### 端到端测试（Playwright）

浏览器级测试，在无头 Chromium 中加载真实的 `lsdc-captcha.mjs` 产物并执行完整的 `solveCaptcha()` 流程——包括 WebRTC offer/answer、DataChannel 挑战握手、行为输入以及 VerifyResult 结构校验。

位置：`web/captcha/e2e/captcha.spec.ts`（Playwright 用例）。
Go 驱动入口：`cmd/server/e2e_test.go`（构建标签 `e2e`）。

**前置准备（每台机器执行一次）：**

```bash
cd web/captcha
npm install
npx playwright install chromium
npm run build   # 生成 dist/lsdc-captcha.mjs
```

---

## 测试命令

```bash
# 端到端测试（Playwright — 需先完成上述前置准备）
CGO_ENABLED=0 go test -tags e2e -timeout 120s \
  -run TestE2E_CaptchaClient ./cmd/server/

# 单元测试（所有包）
go test ./...

# 启用竞态检测器的单元测试
go test -race ./...

# 集成测试
go test -tags integration -race ./...

# 模糊测试：IndexRecord 解析器（运行 30 秒）
go test -fuzz=FuzzIndexRecord -fuzztime=30s ./internal/pool/

# 模糊测试：配置加载器
go test -fuzz=FuzzConfigLoad -fuzztime=30s ./internal/config/

# 模糊测试：DataChannel 消息解析器
go test -fuzz=FuzzDataChannelParse -fuzztime=30s ./internal/webrtc/

# 覆盖率报告（HTML）
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out -o coverage.html

# 按包汇总覆盖率
go test -coverprofile=coverage.out ./... && \
  go tool cover -func=coverage.out | grep -v "^total" | sort -k3 -n
```

---

## 测试数据

### `testdata/pool`

供集成测试和单元测试使用的小型预生成池。它恰好包含 30 帧（10 FPS 下约 3 秒），使用种子 `0xDEADBEEF` 及默认噪声参数生成。

**生成方式**（仅需运行一次，产物已提交至仓库）：

```bash
go run ./cmd/producer \
  --out    testdata/pool \
  --seed   0xDEADBEEF \
  --frames 30 \
  --octaves 4 \
  --persistence 0.5
```

生成的 `.h264` 和 `.idx` 文件均已纳入版本控制。生产环境的 `.gitignore` 会忽略 `.h264` 和 `.idx` 文件，但通过 `testdata/pool/.gitkeep` 的覆盖规则显式保留了 `testdata/pool` 目录下的测试文件。

**在测试中使用**：

```go
pool, err := pool.Load("../../testdata/pool")
require.NoError(t, err)
defer pool.Close()
```

### 伪实现（Fake）

每个依赖接口的包都在其测试包中提供了 `fake_*.go` 文件，内含最小化的内存实现：

| 接口 | 伪实现 | 位置 |
|---|---|---|
| `NaluPool` | `FakeNaluPool` | `internal/pool/fake_pool_test.go` |
| `SessionStore` | `FakeSessionStore` | `internal/session/fake_store_test.go` |
| `NonceStore` | `FakeNonceStore` | `internal/session/fake_nonce_test.go` |
| `Validator` | `FakeValidator` | `internal/validate/fake_validator_test.go` |
| `MetricsCollector` | `FakeCollector` | `internal/metrics/fake_collector_test.go` |
| `AdminStore` | `FakeAdminStore` | `internal/console/store/fake_store_test.go` |
| `AuditLog` | `FakeAuditLog` | `internal/console/audit/fake_log_test.go` |

---

## 覆盖率目标

CI 通过所需的最低行覆盖率：

| 包 | 最低要求 |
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

覆盖率在启用 `-race` 时测量。CI 门禁命令如下：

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

## CI 集成

每次 push 和 pull request 均会在 GitHub Actions 中自动运行测试。

### CI 流水线门禁（按执行顺序）

| 门禁 | 命令 | 是否必过 |
|---|---|---|
| 构建 | `CGO_ENABLED=0 go build ./...` | 是 |
| 静态检查（Vet） | `go vet ./...` | 是 |
| 单元测试 + 竞态检测 | `go test -race ./...` | 是 |
| 集成测试 + 竞态检测 | `go test -tags integration -race ./...` | 是 |
| 覆盖率检查 | 各包最低覆盖率要求（见上表） | 是 |
| 模糊测试冒烟 | `go test -fuzz=Fuzz... -fuzztime=10s`（各目标） | 是 |
| 端到端测试（Playwright） | `go test -tags e2e -timeout 120s -run TestE2E_CaptchaClient ./cmd/server/` | 是（需满足 npm 前置条件） |

### 关键 CI 约束

- 所有构建与测试步骤均设置 `CGO_ENABLED=0`；任何依赖 CGO 的导入都将导致构建门禁失败。
- `testdata/pool` 目录已包含在仓库中，CI 中无需执行生成步骤。
- 所有测试均无需网络访问；WebRTC 集成测试使用 `LSDC_DEV=true`（仅限 localhost ICE，无 TURN）。
- 每次测试运行均启用竞态检测器；无论测试用例本身是否通过，出现数据竞争均会导致 CI 失败。

### 在本地运行完整 CI 套件

```bash
CGO_ENABLED=0 go build ./... && \
go vet ./... && \
go test -race ./... && \
go test -tags integration -race ./...
```
