.PHONY: all build build-server build-producer build-nosh build-calibrate \
        test test-race test-e2e lint \
        frontend frontend-captcha frontend-console \
        deps deps-captcha deps-console \
        playwright-setup \
        clean clean-go clean-frontend clean-playwright clean-bin clean-testdata \
        docker deploy verify-pool

# ── Variables ────────────────────────────────────────────────────────────────

CGO := CGO_ENABLED=0

REGISTRY ?=
TAG      ?= latest

# ── Default ──────────────────────────────────────────────────────────────────

all: deps frontend build

# ── Go ───────────────────────────────────────────────────────────────────────

# Compile-check all packages (no output files).
build:
	$(CGO) go build ./...

# Produce named binaries in the repo root.
build-server:
	$(CGO) go build -o server ./cmd/server

build-producer:
	$(CGO) go build -o producer ./cmd/producer

build-nosh:
	$(CGO) go build -o nosh ./cmd/nosh

build-calibrate:
	$(CGO) go build -o calibrate ./cmd/calibrate

test:
	$(CGO) go test ./...

test-race:
	$(CGO) go test -race ./...

lint:
	go vet ./...

verify-pool:
	@test -n "$(POOL_PATH)" || { echo 'ERROR: POOL_PATH is required. Usage: make verify-pool POOL_PATH=<path>'; exit 1; }
	$(CGO) go run ./scripts/verify-pool $(POOL_PATH)

# ── Frontend ─────────────────────────────────────────────────────────────────

deps-captcha:
	cd web/captcha && npm ci

deps-console:
	cd web/console && npm ci

deps: deps-captcha deps-console

frontend-captcha: deps-captcha
	cd web/captcha && npm run build

frontend-console: deps-console
	cd web/console && npm run build
	rm -rf internal/console/dist
	cp -r web/console/dist internal/console/dist

frontend: frontend-captcha frontend-console

# ── Playwright E2E ───────────────────────────────────────────────────────────
#
# Playwright runs inside a Python venv (venv/).
# Create it once with:  make playwright-setup
# The test target activates the venv inline so you don't need to activate it
# manually before running make test-e2e.
#
# IMPORTANT: test-e2e requires a running LSDC server at E2E_BASE_URL
# (default http://127.0.0.1:8099). Start the server first:
#   LSDC_DEV=true LSDC_CONSOLE_SECRET=... ./server --pool <path>
# or use the Go E2E harness which sets E2E_BASE_URL automatically.

playwright-setup:
	python3 -m venv venv
	venv/bin/pip3 install playwright
	venv/bin/playwright install

test-e2e: deps-captcha
	@test -d venv || $(MAKE) playwright-setup
	@printf 'Checking server at %s...\n' "$${E2E_BASE_URL:-http://127.0.0.1:8099}"
	@curl -sf "$${E2E_BASE_URL:-http://127.0.0.1:8099}/healthz" > /dev/null || \
		{ echo 'ERROR: no server at E2E_BASE_URL. Start lsdc server first (see Makefile comment).'; exit 1; }
	cd web/captcha && PATH="$(CURDIR)/venv/bin:$$PATH" npm run test:e2e

# ── Docker & Deploy ──────────────────────────────────────────────────────────

docker:
	./scripts/deploy.sh $(if $(REGISTRY),--registry $(REGISTRY)) $(if $(TAG),--tag $(TAG))

deploy: docker

# ── Clean ────────────────────────────────────────────────────────────────────

clean-go:
	go clean -cache -testcache

clean-bin:
	rm -f server producer nosh calibrate

clean-frontend:
	rm -rf web/captcha/node_modules web/captcha/dist web/captcha/test-results web/captcha/playwright-report
	rm -rf web/console/node_modules web/console/dist

clean-playwright:
	rm -rf venv

clean-testdata:
	rm -f testdata/pool/admins.json testdata/pool/audit.log

clean: clean-go clean-bin clean-frontend clean-playwright clean-testdata
