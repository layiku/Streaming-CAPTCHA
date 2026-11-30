# LSDC 部署指南

> **语言：** [English](../deploy.md) | **简体中文**

LSDC 以两个容器的形式运行：

| 容器 | 镜像 | 用途 |
|-----------|-------|---------|
| `lsdc-producer` | alpine + ffmpeg | 离线任务 — 生成 NALU 池 |
| `lsdc-server`   | distroless/static | 提供 WebRTC CAPTCHA 服务 + 管理控制台 |

---

## 前置条件

- 已启用 BuildKit 的 Docker 23+
- 已配置指向目标集群的 `kubectl`
- 集群中可用的 1 Gi PVC 存储空间

---

## 镜像构建

在项目根目录构建两个镜像：

```bash
docker build --target producer -t lsdc-producer:latest .
docker build --target server   -t lsdc-server:latest   .
```

打标签并推送至镜像仓库：

```bash
REGISTRY=ghcr.io/myorg
TAG=v1.0.8

docker build --target producer -t ${REGISTRY}/lsdc-producer:${TAG} .
docker build --target server   -t ${REGISTRY}/lsdc-server:${TAG}   .
docker push ${REGISTRY}/lsdc-producer:${TAG}
docker push ${REGISTRY}/lsdc-server:${TAG}
```

更新 `deploy/k8s/pool-job.yaml` 和 `deploy/k8s/server-deployment.yaml`，使用带镜像仓库前缀的镜像名称，并设置 `imagePullPolicy: IfNotPresent`。

---

## 本地开发（docker-compose）

```bash
docker compose -f deploy/docker-compose.yml up -d
```

- Producer 率先运行，将池文件写入命名卷（`pool-data`），随后退出。
- Server 在 producer 完成后启动并加载池文件。
- 池数据卷在服务端以只读方式挂载；`admins.json` 和 `audit.log` 存放在独立的 `lsdc-data` 卷中。
- 管理控制台地址：`http://localhost:8099/console/`
- 默认凭据：`admin` / `changeme123456`

```bash
# 停止服务并删除数据卷
docker compose -f deploy/docker-compose.yml down -v
```

---

## 首次 Kubernetes 部署

使用自动化部署脚本：

```bash
./scripts/deploy.sh
```

或按顺序手动应用清单文件：

```bash
kubectl apply -f deploy/k8s/namespace.yaml
kubectl apply -f deploy/k8s/pool-pvc.yaml
kubectl apply -f deploy/k8s/data-pvc.yaml
kubectl apply -f deploy/k8s/configmap.yaml
kubectl apply -f deploy/k8s/secret.yaml

# 运行池生成任务并等待完成
kubectl apply -f deploy/k8s/pool-job.yaml
kubectl wait --for=condition=complete job/lsdc-producer -n lsdc --timeout=300s

# 部署服务端
kubectl apply -f deploy/k8s/server-deployment.yaml
kubectl apply -f deploy/k8s/server-service.yaml
kubectl apply -f deploy/k8s/server-hpa.yaml

kubectl rollout status deployment/lsdc-server -n lsdc --timeout=120s
```

### 验证部署

```bash
kubectl get pods -n lsdc
kubectl exec -n lsdc deploy/lsdc-server -- wget -qO- http://localhost:8099/healthz
kubectl exec -n lsdc deploy/lsdc-server -- wget -qO- http://localhost:8099/readyz
```

---

## 滚动更新

```bash
# 1. 构建并推送新镜像
docker build --target server -t ghcr.io/myorg/lsdc-server:v1.1.0 .
docker push ghcr.io/myorg/lsdc-server:v1.1.0

# 2. 更新 Deployment 镜像
kubectl set image deployment/lsdc-server \
  server=ghcr.io/myorg/lsdc-server:v1.1.0 -n lsdc

# 3. 监控发布状态
kubectl rollout status deployment/lsdc-server -n lsdc
```

---

## 池重新生成

使用新的种子重新运行 producer 任务，以轮换挑战池：

```bash
# 删除已有 Job（Kubernetes Job 不可变）
kubectl delete job lsdc-producer -n lsdc

# 重新应用（在 pool-job.yaml 中添加 --seed 参数以生成新的池变体）
kubectl apply -f deploy/k8s/pool-job.yaml
kubectl wait --for=condition=complete job/lsdc-producer -n lsdc --timeout=300s
```

运行中的服务端可通过管理控制台（`POST /console/api/pool/swap`）热切换池文件，而不会断开活跃会话。

---

## 回滚

### 服务端回滚（Kubernetes）

回滚到上一个 ReplicaSet 修订版本：

```bash
kubectl rollout undo deployment/lsdc-server -n lsdc
kubectl rollout status deployment/lsdc-server -n lsdc
```

回滚到指定修订版本：

```bash
# 查看修订历史
kubectl rollout history deployment/lsdc-server -n lsdc

# 回滚至修订版本 N
kubectl rollout undo deployment/lsdc-server -n lsdc --to-revision=N
```

### docker-compose 回滚

```bash
# 停止当前容器
docker compose -f deploy/docker-compose.yml down

# 将旧版本镜像重新标记为 latest
docker tag lsdc-server:v1.0.8 lsdc-server:latest

# 重新启动
docker compose -f deploy/docker-compose.yml up -d
```

### 池回滚

如果新生成的池导致验证失败，可从备份恢复：

```bash
# 通过临时调试 Pod 将旧的池快照复制回 PVC
kubectl run pool-restore --rm -it --restart=Never \
  --image=busybox:musl \
  --overrides='{"spec":{"volumes":[{"name":"pool","persistentVolumeClaim":{"claimName":"pool-data"}}],"containers":[{"name":"restore","image":"busybox:musl","command":["sh"],"stdin":true,"tty":true,"volumeMounts":[{"name":"pool","mountPath":"/pool"}]}]}}' \
  -n lsdc
# 在 Pod 内：用备份副本覆盖 /pool/pool.h264 和 /pool/pool.idx
```

---

## 环境变量配置参考

所有配置项均可通过环境变量或在 `deploy/lsdc.yaml` 中提供。环境变量优先级高于配置文件。

| 环境变量 | 默认值 | 说明 |
|----------|---------|-------------|
| `LSDC_ADDR` | `0.0.0.0:8099` | 监听地址 |
| `LSDC_POOL_PATH` | *（必填）* | NALU 池目录路径（`pool.h264`、`pool.idx`） |
| `LSDC_DATA_PATH` | *（默认同 `LSDC_POOL_PATH`）* | `admins.json` 与 `audit.log` 的存储路径；单独配置后可将池卷以只读方式挂载 |
| `LSDC_CONFIG` | *（可选）* | `lsdc.yaml` 配置文件路径 |
| `LSDC_DEV` | `false` | 开发模式：仅限 localhost ICE、放宽超时时间 |
| `LSDC_CONSOLE_SECRET` | *（必填，≥32 字节）* | HMAC-SHA256 会话签名密钥 |
| `LSDC_ADMIN_BCRYPT_COST` | `12` | bcrypt 成本因子（最小 12） |
| `LSDC_ADMIN_SEED_USER` | *（可选）* | 首次运行初始化管理员账户的用户名 |
| `LSDC_ADMIN_SEED_PASS` | *（可选）* | 首次运行初始化管理员账户的密码 |

敏感配置（`LSDC_CONSOLE_SECRET`、`LSDC_ADMIN_SEED_PASS`）存储在 `lsdc-secret` Kubernetes Secret 中。部署至生产环境前，请使用 base64 编码后的值更新 `deploy/k8s/secret.yaml`。

---

## 健康检查端点

| 端点 | HTTP 状态码 | 含义 |
|----------|-------------|---------|
| `/healthz` | 始终 `200` | 存活探针 — 进程正在运行 |
| `/readyz`  | `200` / `503` | 就绪探针 — 池已加载且服务就绪 |
