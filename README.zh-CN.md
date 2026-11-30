<p align="center">
  <img src="docs/logo.jpg" alt="LSDC Logo" width="140" height="140" />
</p>

<h1 align="center">LSDC — 实时流动态挑战验证码</h1>

<p align="center">
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.22+" /></a>
  <a href="https://github.com/pion/webrtc"><img src="https://img.shields.io/badge/WebRTC-pion%2Fv3-333333?logo=webrtc&logoColor=white" alt="WebRTC pion/v3" /></a>
  <a href="https://react.dev/"><img src="https://img.shields.io/badge/Console-React%2018%20%2B%20TypeScript-61DAFB?logo=react&logoColor=black" alt="React 18 + TypeScript" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-green.svg" alt="License: MIT" /></a>
</p>

<p align="center">
  <a href="README.md">English</a> | <strong>简体中文</strong>
</p>

**LSDC（Live-Stream Dynamic Challenge）** 是一款可自托管、基于 **WebRTC 实时 H.264 视频流** 的反机器人 CAPTCHA 系统，结合 RTCP 延迟绑定帧校验、CIELAB 感知色差诱饵过滤与指针行为生物特征评分，有效抵御自动化脚本与录制重放攻击。

单个静态编译的 Go 二进制文件（`CGO_ENABLED=0`）即可同时提供 WebRTC 验证码引擎与内嵌 React 管理控制台，支持 WebSocket 实时指标监控、热/冷 NALU 池无缝切换、会话管理与不可变审计日志。

---

## 核心特性

- **实时 H.264 视频挑战** — 通过 WebRTC（`pion/webrtc/v3`）推送 320×240、10 FPS 的 H.264 Annex-B 视频流，离线采用 3D Perlin 噪声渲染（禁用周期性 `sin(t)`）。
- **CIELAB 感知脉冲与诱饵帧机制** — 有效脉冲扇区满足 CIELAB $\Delta L^* \ge 30$ 且 $\Delta C^* \ge 15$；诱饵帧（$\Delta L^* < 15$）在校验阶段会被直接拦截。
- **零拷贝 `mmap` NALU 池与热/冷切换** — 预编码的 `.h264` + 定长 `.idx` 索引文件在加载与每次读取时均执行 CRC32 校验，支持在线轮换而不中断在途会话。
- **7 阶段验证流水线** — 依次校验单次 Nonce、资源池纪元（`pool_epoch`）、基于 RTCP 实测 RTT 补偿的帧窗口（$\pm 2$ 帧）、诱饵帧拦截、320×240 像素圆环空间几何以及 4 维鼠标行为评分。
- **内嵌 Web 管理控制台** — 单二进制内置 React 18 SPA（`/console/`），具备 HMAC-SHA256 签名 Cookie、双提交 CSRF、bcrypt（$\text{cost} \ge 12$）、暴力破解锁定、JSONL 审计日志及 1 秒周期 WebSocket 实时指标推送。
- **云原生与安全加固** — 多阶段 Dockerfile（`distroless/static:nonroot`）、Docker Compose 与完整 Kubernetes 清单（PVC、Job、Deployment、HPA、探针）。

---

## 工作原理

```text
浏览器 (lsdc-captcha)               LSDC 服务端                        NALU 池 (mmap)
        │                                │                                     │
        │  POST /offer (SDP offer)       │                                     │
        ├───────────────────────────────►│  创建会话 + 单次 Nonce              │
        │  SDP answer                    │  记录 pool_epoch                    │
        │◄───────────────────────────────┤                                     │
        │                                │                                     │
        │  ICE / DTLS / SRTP 握手        │                                     │
        ├───────────────────────────────►│                                     │
        │                                │                                     │
        │  DataChannel "captcha"         │                                     │
        │  { type: "challenge", nonce }  │                                     │
        │◄───────────────────────────────┤                                     │
        │                                │                                     │
        │  H.264 RTP 视频流 (10 FPS) ◄───┼──── CRC32 校验读取 NALU ────────────┤
        │  (3D Perlin 圆环 + 脉冲)       │     跟踪 ServerFrame 与 RTCP RTT    │
        │                                │                                     │
        │  DataChannel "captcha"         │                                     │
        │  { nonce, reportedFrame,       │  7 阶段验证流水线:                  │
        │    clickX, clickY,             │  1. 单次 Nonce 消耗                 │
        │    timingSamples, behavioral } │  2. 资源池纪元校验                  │
        ├───────────────────────────────►│  3. RTT 帧号补偿 (RTT/2)            │
        │                                │  4. 时间容差窗口 (±2 帧)            │
        │  { type: "result", pass,       │  5. 脉冲 ΔL* + 320×240 圆环空间校验 │
        │    token, reason, escalate }   │  6. 4 维行为生物特征评分            │
        │◄───────────────────────────────┤  7. 放行 / 升级验证 / 拒绝          │
```

### 7 阶段验证流水线

| 阶段 | 校验项 | 说明 |
|-----:|--------|------|
| 1 | **Nonce 校验** | 密码学随机单次凭证，首次消费即失效，防止重放。 |
| 2 | **Pool Epoch 校验** | 会话创建时记录的 `pool_epoch` 必须与当前热池纪元一致。 |
| 3 | **RTT 延迟补偿** | 基于实时 RTCP Receiver Report 计算 `expectedFrame = ServerFrame - round(RTT / 2 / 100ms)`。 |
| 4 | **时间容差窗口** | 要求 `|ReportedFrame - expectedFrame| <= ToleranceFrames`（默认 `2` 帧）。 |
| 5 | **亮度与空间几何** | 拒绝诱饵帧（`DeltaL* < 30`），并将点击坐标还原至 320×240 像素空间校验圆环半径（`70–100 px`）与角度（`±30°`）。 |
| 6 | **行为生物特征** | 融合曲率熵、Fitts 定律偏差、速度变异系数与点击后停顿 4 项加权评分。 |
| 7 | **最终决策** | 签发 HMAC-SHA256 验证 Token（`Pass`）、触发升级挑战（`Escalate`）或直接拒绝（`Reject`）。 |

---

## 快速开始

> **平台说明**：服务端使用 POSIX `mmap`（`syscall.Mmap`）零拷贝读取 NALU 池，目标运行环境为 **Linux / macOS / Docker / Kubernetes**。在 Windows 上请通过 Docker 或 WSL2 运行。

### 方式一：Docker Compose（推荐）

```bash
docker compose -f deploy/docker-compose.yml up -d
```

`producer` 服务会先生成初始 NALU 池并退出，随后 `server` 自动启动。

- **管理控制台**：`http://localhost:8099/console/`
- **默认开发账号**：`admin` / `changeme123456`（生产部署前务必修改）
- **健康检查**：`GET /healthz`、`GET /readyz`

停止并清理数据卷：

```bash
docker compose -f deploy/docker-compose.yml down -v
```

### 方式二：本地 Go 启动（Linux / macOS）

**前置依赖**：Go 1.22+、Node.js 20+、`$PATH` 中可用的 `ffmpeg`。

```bash
# 1. 构建前端产物（将管理台嵌入 internal/console/dist）
make frontend

# 2. 生成 NALU 视频池（360 帧 = 10 FPS 下 36 秒循环）
go run ./cmd/producer --out /tmp/lsdc-pool --frames 360

# 3. 启动服务端
export LSDC_POOL_PATH=/tmp/lsdc-pool
export LSDC_DATA_PATH=/tmp/lsdc-data
export LSDC_CONSOLE_SECRET="$(openssl rand -base64 32)"
export LSDC_ADMIN_SEED_USER=admin
export LSDC_ADMIN_SEED_PASS=changeme123456
export LSDC_DEV=true
go run ./cmd/server
```

### 方式三：Kubernetes 部署

```bash
# 构建镜像
docker build --target producer -t lsdc-producer:latest .
docker build --target server   -t lsdc-server:latest   .

# 先将 deploy/k8s/secret.yaml 替换为生产密钥，再执行部署
./scripts/deploy.sh
```

完整滚动更新、池轮换与回滚流程见 [`docs/zh-CN/deploy.md`](docs/zh-CN/deploy.md)。

---

## 浏览器客户端 SDK

`web/captcha/` 提供简洁的 TypeScript 异步入口：

```ts
import { solveCaptcha } from "./web/captcha/src";

const container = document.getElementById("captcha-box")!;
const result = await solveCaptcha(container, "/offer");

if (result.pass) {
  console.log("验证通过，Token:", result.token);
} else if (result.escalate) {
  console.log("需要二次升级验证");
} else {
  console.log("验证失败:", result.reason);
}
```

---

## 目录结构

```text
.
├── cmd/
│   ├── server/          # 主服务二进制（HTTP + WebRTC + 管理控制台）
│   ├── producer/        # 离线 NALU 池生成器（3D Perlin + ffmpeg）
│   ├── calibrate/       # 行为评分器评估与权重网格校准工具
│   └── nosh/            # distroless 镜像使用的非交互式 /bin/sh 占位程序
├── internal/
│   ├── color/           # CIELAB 色彩空间转换（DeltaL*, DeltaC*）
│   ├── config/          # YAML + 环境变量配置加载器
│   ├── console/         # 内嵌 SPA + 认证、REST API、WebSocket、审计日志、账号存储
│   ├── encoder/         # 流水线化 ffmpeg H.264 Annex-B 编码封装
│   ├── health/          # /healthz 与 /readyz 探针处理
│   ├── metrics/         # 无锁原子指标采集器（1 秒快照）
│   ├── pool/            # mmap NALU 池、24 字节 .idx 读取器、热/冷切换
│   ├── renderer/        # 320×240 3D Perlin 噪声圆环与脉冲渲染器
│   ├── session/         # 带 TTL 的会话存储与单次 Nonce 存储
│   ├── validator/       # 7 阶段验证流水线与行为评分器
│   └── webrtc/          # pion/webrtc v3 服务端、RTCP RTT 采集、限流器
├── web/
│   ├── captcha/         # TypeScript WebRTC 客户端 SDK 与 Playwright E2E 用例
│   └── console/         # React 18 + TypeScript + Tailwind + Recharts 管理后台
├── deploy/
│   ├── docker-compose.yml
│   ├── lsdc.yaml        # 默认调优配置
│   └── k8s/             # Kubernetes 部署清单
├── docs/                # 英文架构/接口/控制台/部署/测试文档与 Mermaid 图表
│   └── zh-CN/           # 中文文档与图表
├── scripts/             # deploy.sh 与视频池校验脚本
├── testdata/            # 合成行为语料（人类与机器人 JSONL）
├── Dockerfile           # 多阶段构建（producer + distroless server）
└── Makefile             # 构建、测试、前端、E2E、Docker 与清理命令
```

---

## 配置说明

所有参数均可通过环境变量配置，且环境变量优先级高于 `LSDC_CONFIG` 指定的 YAML 文件（`deploy/lsdc.yaml`）。

### 必填环境变量

| 变量名 | 说明 |
|--------|------|
| `LSDC_CONSOLE_SECRET` | HMAC-SHA256 签名密钥（**至少 32 字节**，未设置或长度不足时服务拒绝启动）。 |
| `LSDC_POOL_PATH` | 包含 `pool.h264` 与 `pool.idx` 的目录路径；加载成功后 `/readyz` 返回 `200`。 |

### 可选环境变量

| 变量名 | 默认值 | 说明 |
|--------|--------|------|
| `LSDC_DATA_PATH` | `LSDC_POOL_PATH` | 存放 `admins.json` 与 `audit.log` 的目录（单独指定以便池卷只读挂载）。 |
| `LSDC_ADDR` | `0.0.0.0:8099` | HTTP 监听地址。 |
| `LSDC_DEV` | `false` | 开发模式（仅本地 ICE 候选与宽松超时）。 |
| `LSDC_CONFIG` | *(无)* | YAML 调优配置文件路径（如 `deploy/lsdc.yaml`）。 |
| `LSDC_ADMIN_BCRYPT_COST` | `12` | bcrypt 计算轮数（最低 `12`）。 |
| `LSDC_ADMIN_SEED_USER` | *(无)* | 首次启动自动创建的超级管理员用户名。 |
| `LSDC_ADMIN_SEED_PASS` | *(无)* | 首次启动自动创建的超级管理员密码。 |

### 调优参数（`deploy/lsdc.yaml`）

| 配置项 | 默认值 | 范围 | 说明 |
|--------|--------|------|------|
| `max_sessions` | `10000` | `1–1000000` | 最大并发验证码会话数 |
| `session_ttl` | `30s` | `10s–120s` | 会话超时生命周期 |
| `tolerance_frames` | `2` | `1–5` | 时间容差窗口（`±N` 帧） |
| `behavior_threshold` | `0.70` | `0.50–0.99` | 行为评分升级阈值 |
| `rate_limit_per_min` | `10` | `1–1000` | 单 IP `/offer` 每分钟限流 |
| `dc_msg_rate_limit` | `10` | `1–1000` | 单会话 DataChannel 每分钟消息上限 |
| `pool_swap_interval_min` | `10` | `1–1440` | 自动池轮换间隔（分钟） |

---

## API 概览

### 公开接口

| 方法 | 路径 | 说明 |
|------|------|------|
| `POST` | `/offer` | WebRTC SDP Offer/Answer 协商 |
| `GET` | `/healthz` | 存活探针（恒返 `200`） |
| `GET` | `/readyz` | 就绪探针（池加载成功返 `200`，否则 `503`） |

### 管理控制台接口（`/console/api/*`）

所有管理接口均需携带 HMAC 签名的会话 Cookie；写操作还需携带双提交 `X-CSRF-Token` 请求头。

- **认证**：`POST /login`、`POST /logout`、`GET /me`
- **会话**：`GET /sessions`、`DELETE /sessions/{id}`
- **视频池**：`GET /pool`、`POST /pool/swap`
- **配置**：`GET /config`、`PATCH /config`
- **指标与审计**：`GET /metrics`、`GET /audit`、`WS /console/ws`
- **管理员（仅 superadmin）**：`GET /admins`、`POST /admins`、`PUT /admins/{id}/password`、`DELETE /admins/{id}`

完整接口规范请查看 [`docs/zh-CN/console.md`](docs/zh-CN/console.md) 与 [`docs/zh-CN/interfaces.md`](docs/zh-CN/interfaces.md)。

---

## 开发与测试

```bash
make              # 安装前端依赖、构建 SPA 并编译全部 Go 包
make test         # 运行 Go 单元测试（CGO_ENABLED=0）
make test-race    # 启用竞态检测运行测试
make lint         # 运行 go vet ./...
make frontend     # 构建 web/captcha 与 web/console（并同步到 internal/console/dist）
make clean        # 清理编译产物、缓存、node_modules 与测试报告
```

### 行为评分器校准

基于标注语料评估或网格搜索权重：

```bash
go run ./cmd/calibrate --optimize
```

### 端到端测试（Playwright E2E）

```bash
make playwright-setup
make test-e2e
```

集成测试与 Fuzz 测试详见 [`docs/zh-CN/testing.md`](docs/zh-CN/testing.md)。

---

## 安全模型

- **防重放与防伪造**：单次 Nonce、`pool_epoch` 绑定以及基于 RTCP 补偿的 `ServerFrame` 校验。
- **视频池完整性**：加载与每次读取 NALU 均执行 CRC32 校验，池存储卷支持只读挂载。
- **管理台加固**：常量时间 HMAC 校验（`hmac.Equal`）、双提交 CSRF、bcrypt（$\text{cost} \ge 12$）、5 次失败锁定与追加式 JSONL 审计日志。
- **最小化容器攻击面**：静态 `CGO_ENABLED=0` 二进制，以非 root 用户（`uid 65534`）运行于 `distroless/static:nonroot`。

---

## 项目文档

- [系统架构规范](docs/zh-CN/architecture.md)
- [接口与协议设计](docs/zh-CN/interfaces.md)
- [管理控制台参考](docs/zh-CN/console.md)
- [部署与运维指南](docs/zh-CN/deploy.md)
- [测试指南](docs/zh-CN/testing.md)
- [Mermaid 图表规范](docs/zh-CN/mermaid-style.md)

---

## 版权与许可证

版权所有 © 2026，由 **Liu Han**（<18810302@qq.com>）和 **ChuangCache Ltd.** 共同所有。

本项目基于 [MIT License](LICENSE) 开源发布。
