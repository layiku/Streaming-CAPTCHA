# LSDC Deployment Guide

> **Language:** **English** | [简体中文](zh-CN/deploy.md)

LSDC runs as two containers:

| Container | Image | Purpose |
|-----------|-------|---------|
| `lsdc-producer` | alpine + ffmpeg | Offline job — generates NALU pool |
| `lsdc-server`   | distroless/static | Serves WebRTC CAPTCHA + admin console |

---

## Prerequisites

- Docker 23+ with BuildKit enabled
- `kubectl` configured to target cluster
- 1 Gi PVC storage available in the cluster

---

## Image Build

Build both images from the project root:

```bash
docker build --target producer -t lsdc-producer:latest .
docker build --target server   -t lsdc-server:latest   .
```

To tag and push to a registry:

```bash
REGISTRY=ghcr.io/myorg
TAG=v1.0.8

docker build --target producer -t ${REGISTRY}/lsdc-producer:${TAG} .
docker build --target server   -t ${REGISTRY}/lsdc-server:${TAG}   .
docker push ${REGISTRY}/lsdc-producer:${TAG}
docker push ${REGISTRY}/lsdc-server:${TAG}
```

Update `deploy/k8s/pool-job.yaml` and `deploy/k8s/server-deployment.yaml` to use
the registry-prefixed image names and set `imagePullPolicy: IfNotPresent`.

---

## Local Development (docker-compose)

```bash
docker compose -f deploy/docker-compose.yml up -d
```

- Producer runs first, writes pool to a named volume (`pool-data`), then exits.
- Server starts after producer completes and loads the pool.
- Pool volume is mounted read-only on the server; `admins.json` and `audit.log` go to a separate `lsdc-data` volume.
- Admin console at `http://localhost:8099/console/`
- Default credentials: `admin` / `changeme123456`

```bash
# Tear down and remove volumes
docker compose -f deploy/docker-compose.yml down -v
```

---

## First-time Kubernetes Deployment

Use the automated deploy script:

```bash
./scripts/deploy.sh
```

Or apply manifests manually in order:

```bash
kubectl apply -f deploy/k8s/namespace.yaml
kubectl apply -f deploy/k8s/pool-pvc.yaml
kubectl apply -f deploy/k8s/data-pvc.yaml
kubectl apply -f deploy/k8s/configmap.yaml
kubectl apply -f deploy/k8s/secret.yaml

# Run pool producer job and wait for completion
kubectl apply -f deploy/k8s/pool-job.yaml
kubectl wait --for=condition=complete job/lsdc-producer -n lsdc --timeout=300s

# Deploy server
kubectl apply -f deploy/k8s/server-deployment.yaml
kubectl apply -f deploy/k8s/server-service.yaml
kubectl apply -f deploy/k8s/server-hpa.yaml

kubectl rollout status deployment/lsdc-server -n lsdc --timeout=120s
```

### Verify

```bash
kubectl get pods -n lsdc
kubectl exec -n lsdc deploy/lsdc-server -- wget -qO- http://localhost:8099/healthz
kubectl exec -n lsdc deploy/lsdc-server -- wget -qO- http://localhost:8099/readyz
```

---

## Rolling Update

```bash
# 1. Build and push new image
docker build --target server -t ghcr.io/myorg/lsdc-server:v1.1.0 .
docker push ghcr.io/myorg/lsdc-server:v1.1.0

# 2. Update deployment image
kubectl set image deployment/lsdc-server \
  server=ghcr.io/myorg/lsdc-server:v1.1.0 -n lsdc

# 3. Monitor rollout
kubectl rollout status deployment/lsdc-server -n lsdc
```

---

## Pool Regeneration

Re-run the producer job with a new seed to rotate the challenge pool:

```bash
# Delete existing job (jobs are immutable)
kubectl delete job lsdc-producer -n lsdc

# Re-apply (add --seed flag in pool-job.yaml for a new pool variation)
kubectl apply -f deploy/k8s/pool-job.yaml
kubectl wait --for=condition=complete job/lsdc-producer -n lsdc --timeout=300s
```

The running server will hot-swap the pool via the admin console
(`POST /console/api/pool/swap`) without dropping active sessions.

---

## Rollback

### Server rollback (Kubernetes)

Roll back to the previous ReplicaSet revision:

```bash
kubectl rollout undo deployment/lsdc-server -n lsdc
kubectl rollout status deployment/lsdc-server -n lsdc
```

Roll back to a specific revision:

```bash
# List revision history
kubectl rollout history deployment/lsdc-server -n lsdc

# Undo to revision N
kubectl rollout undo deployment/lsdc-server -n lsdc --to-revision=N
```

### docker-compose rollback

```bash
# Stop current containers
docker compose -f deploy/docker-compose.yml down

# Re-tag a previous image as latest
docker tag lsdc-server:v1.0.8 lsdc-server:latest

# Restart
docker compose -f deploy/docker-compose.yml up -d
```

### Pool rollback

If a newly generated pool causes validation failures, restore from a backup:

```bash
# Copy a previous pool snapshot into the PVC via a debug pod
kubectl run pool-restore --rm -it --restart=Never \
  --image=busybox:musl \
  --overrides='{"spec":{"volumes":[{"name":"pool","persistentVolumeClaim":{"claimName":"pool-data"}}],"containers":[{"name":"restore","image":"busybox:musl","command":["sh"],"stdin":true,"tty":true,"volumeMounts":[{"name":"pool","mountPath":"/pool"}]}]}}' \
  -n lsdc
# Inside the pod: overwrite /pool/pool.h264 and /pool/pool.idx with backup copies
```

---

## Environment Configuration Reference

All config values can be provided as environment variables or in `deploy/lsdc.yaml`.
Environment variables take precedence over the config file.

| Variable | Default | Description |
|----------|---------|-------------|
| `LSDC_ADDR` | `0.0.0.0:8099` | Listen address |
| `LSDC_POOL_PATH` | *(required)* | Path to NALU pool directory (`pool.h264`, `pool.idx`) |
| `LSDC_DATA_PATH` | *(defaults to `LSDC_POOL_PATH`)* | Path for `admins.json` and `audit.log`; set separately to mount the pool volume read-only |
| `LSDC_CONFIG` | *(optional)* | Path to `lsdc.yaml` config file |
| `LSDC_DEV` | `false` | Dev mode: localhost-only ICE, relaxed timeouts |
| `LSDC_CONSOLE_SECRET` | *(required, ≥32 bytes)* | HMAC-SHA256 session signing secret |
| `LSDC_ADMIN_BCRYPT_COST` | `12` | bcrypt cost factor (min 12) |
| `LSDC_ADMIN_SEED_USER` | *(optional)* | Username for first-run admin account seeding |
| `LSDC_ADMIN_SEED_PASS` | *(optional)* | Password for first-run admin account seeding |

Secrets (`LSDC_CONSOLE_SECRET`, `LSDC_ADMIN_SEED_PASS`) are stored in the
`lsdc-secret` Kubernetes Secret. Update `deploy/k8s/secret.yaml` with
base64-encoded values before deploying to production.

---

## Health Endpoints

| Endpoint | HTTP status | Meaning |
|----------|-------------|---------|
| `/healthz` | `200` always | Liveness probe — process is running |
| `/readyz`  | `200` / `503` | Readiness probe — pool loaded and ready |
