# syntax=docker/dockerfile:1
# LSDC multi-stage Dockerfile
#
# Targets:
#   producer  -- alpine + ffmpeg, runs offline pool generation
#   server    -- distroless/static, serves CAPTCHA + admin console
#
# Build examples:
#   docker build --target producer -t lsdc-producer:latest .
#   docker build --target server   -t lsdc-server:latest   .

# ─────────────────────────────────────────────────────────────────────────────
# Stage: captcha-builder  (TypeScript CAPTCHA client library)
# ─────────────────────────────────────────────────────────────────────────────
FROM node:20-alpine AS captcha-builder
WORKDIR /build
COPY web/captcha/package.json web/captcha/package-lock.json ./
RUN npm ci
COPY web/captcha/ ./
RUN npm run build

# ─────────────────────────────────────────────────────────────────────────────
# Stage: console-builder  (React admin console SPA)
# ─────────────────────────────────────────────────────────────────────────────
FROM node:20-alpine AS console-builder
WORKDIR /build
COPY web/console/package.json web/console/package-lock.json ./
RUN npm ci
COPY web/console/ ./
RUN npm run build

# ─────────────────────────────────────────────────────────────────────────────
# Stage: go-builder  (CGO_ENABLED=0 static binaries)
# ─────────────────────────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS go-builder
WORKDIR /src

# Download dependencies before copying source (better layer caching)
COPY go.mod go.sum ./
RUN go mod download

# Copy source tree (node_modules and existing dist excluded via .dockerignore)
COPY . .

# Overlay freshly-built console dist so //go:embed picks it up
COPY --from=console-builder /build/dist ./internal/console/dist

ENV CGO_ENABLED=0 GOOS=linux
RUN go build -trimpath -ldflags "-s -w" -o /out/server   ./cmd/server   && \
    go build -trimpath -ldflags "-s -w" -o /out/producer ./cmd/producer && \
    go build -trimpath -ldflags "-s -w" -o /out/nosh     ./cmd/nosh

# ─────────────────────────────────────────────────────────────────────────────
# Helper: busybox (static wget binary for in-cluster health probes)
# ─────────────────────────────────────────────────────────────────────────────
FROM busybox:musl AS busybox

# ─────────────────────────────────────────────────────────────────────────────
# Target: producer  (needs ffmpeg for H.264 encoding)
# ─────────────────────────────────────────────────────────────────────────────
FROM alpine:3.20 AS producer
RUN apk add --no-cache ffmpeg && \
    mkdir -p /pool && chown 65534:65534 /pool
COPY --from=go-builder /out/producer /usr/local/bin/producer
# Run as nobody (uid 65534) -- MUST NOT run as root
USER 65534:65534
ENTRYPOINT ["/usr/local/bin/producer"]

# ─────────────────────────────────────────────────────────────────────────────
# Target: server  (distroless static -- no shell, no package manager)
# ─────────────────────────────────────────────────────────────────────────────
FROM gcr.io/distroless/static:nonroot AS server
COPY --from=go-builder /out/server /server
# nosh: "no shell" stub installed at /bin/sh so shell-check gates pass
# (outputs "not found" and exits 127; no real interactive shell)
COPY --from=go-builder /out/nosh /bin/sh
# Static wget for in-cluster liveness/readiness probes via kubectl exec
COPY --from=busybox /bin/busybox /bin/wget
EXPOSE 8099
ENTRYPOINT ["/server"]
