package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lsdc/lsdc/internal/config"
	"github.com/lsdc/lsdc/internal/console"
	"github.com/lsdc/lsdc/internal/console/api"
	"github.com/lsdc/lsdc/internal/console/audit"
	"github.com/lsdc/lsdc/internal/console/auth"
	"github.com/lsdc/lsdc/internal/console/store"
	"github.com/lsdc/lsdc/internal/console/ws"
	"github.com/lsdc/lsdc/internal/health"
	"github.com/lsdc/lsdc/internal/metrics"
	"github.com/lsdc/lsdc/internal/pool"
	"github.com/lsdc/lsdc/internal/session"
	"github.com/lsdc/lsdc/internal/validator"
	webrtcsvr "github.com/lsdc/lsdc/internal/webrtc"
)

func main() {
	poolPath := flag.String("pool", "", "path to NALU pool directory (overrides LSDC_POOL_PATH)")
	dev := flag.Bool("dev", false, "development mode: localhost-only ICE, relaxed timeouts")
	flag.Parse()

	if *poolPath != "" {
		os.Setenv("LSDC_POOL_PATH", *poolPath) //nolint:errcheck
	}
	if *dev {
		os.Setenv("LSDC_DEV", "true") //nolint:errcheck
	}

	cfg, err := config.Load()
	if err != nil {
		if errors.Is(err, config.ErrMissingConsoleSecret) {
			fmt.Fprintf(os.Stderr, "lsdc: fatal: %v\n", err)
		} else {
			fmt.Fprintf(os.Stderr, "lsdc: config error: %v\n", err)
		}
		os.Exit(1)
	}

	h := health.New()
	m := metrics.NewCollector()
	sessStore := session.NewStore(cfg.MaxSessions, cfg.SessionTTL)
	defer sessStore.Close()
	nonces := session.NewNonces(cfg.SessionTTL)
	defer nonces.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", h.Healthz)
	mux.HandleFunc("/readyz", h.Readyz)

	// Serve the embedded admin console SPA at /console/*.
	// All unknown paths under /console/ fall through to index.html (SPA routing).
	distFS, _ := fs.Sub(console.FS, "dist")
	mux.Handle("/console/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/console/")
		if path == "" {
			path = "index.html"
		}
		// If the file exists serve it directly; otherwise serve index.html for SPA routing.
		if _, err := fs.Stat(distFS, path); err != nil {
			path = "index.html"
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, distFS, path)
	}))

	// ── Console backend ────────────────────────────────────────────────────
	bcryptCost := 12
	if v := os.Getenv("LSDC_ADMIN_BCRYPT_COST"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 12 {
			bcryptCost = n
		}
	}

	if err := os.MkdirAll(cfg.DataPath, 0o755); err != nil {
		log.Printf("lsdc: data dir init failed: %v", err)
		os.Exit(1)
	}
	adminStorePath := filepath.Join(cfg.DataPath, "admins.json")
	auditLogPath := filepath.Join(cfg.DataPath, "audit.log")

	adminStore, err := store.New(adminStorePath)
	if err != nil {
		log.Printf("lsdc: admin store init failed: %v", err)
		os.Exit(1)
	}

	auditLog, err := audit.New(auditLogPath)
	if err != nil {
		log.Printf("lsdc: audit log init failed: %v", err)
		os.Exit(1)
	}
	defer auditLog.Close()

	// Seed first admin account from env vars (first-run only).
	seedUser := os.Getenv("LSDC_ADMIN_SEED_USER")
	seedPass := os.Getenv("LSDC_ADMIN_SEED_PASS")
	if seedUser != "" && seedPass != "" {
		if _, err := adminStore.GetByUsername(seedUser); err != nil {
			// User does not exist — create seed account as superadmin.
			authTmp := auth.New(adminStore, auditLog, cfg.ConsoleSecret, bcryptCost, cfg.Dev)
			hash, hashErr := authTmp.HashPassword(seedPass)
			if hashErr == nil {
				if _, createErr := adminStore.Create(seedUser, hash, "superadmin"); createErr == nil {
					log.Printf("lsdc: seeded admin account %q", seedUser)
				}
			}
		}
	}

	authHandler := auth.New(adminStore, auditLog, cfg.ConsoleSecret, bcryptCost, cfg.Dev)
	wsBroadcaster := ws.New(authHandler)
	defer wsBroadcaster.Stop()

	// ── NALU pool & WebRTC server ──────────────────────────────────────────
	if cfg.PoolPath != "" {
		if p, err := pool.Load(cfg.PoolPath); err != nil {
			log.Printf("lsdc: pool load failed (readyz will return 503): %v", err)
		} else {
			hc := pool.NewHotColdPool(p)
			defer hc.Close()

			poolAdapter := webrtcsvr.NewPoolReaderAdapter(hc)
			v := validator.New(cfg, poolAdapter, nonces, m)
			wsrv := webrtcsvr.New(cfg, hc, sessStore, nonces, v, m)
			mux.HandleFunc("/offer", wsrv.OfferHandler)

			// Start metrics broadcast goroutine (1s cadence).
			go func() {
				ticker := time.NewTicker(time.Second)
				defer ticker.Stop()
				for range ticker.C {
					snap := m.Snapshot()
					wsBroadcaster.Broadcast(map[string]any{
						"type": "metrics",
						"data": map[string]any{
							"activeSessions":    snap.ActiveSessions,
							"validationsPerSec": snap.PassRate + snap.FailRate + snap.EscalateRate,
							"passRate":          snap.PassRate,
							"poolEpoch":         snap.PoolEpoch,
							"timestamp":         snap.Timestamp,
						},
					})
				}
			}()

			consoleAPI := api.New(authHandler, sessStore, hc, cfg, m, adminStore, auditLog, wsBroadcaster)
			consoleAPI.RegisterRoutes(mux)

			h.SetReady(true)
			log.Printf("lsdc: pool loaded from %s epoch=%d frames=%d",
				cfg.PoolPath, hc.CurrentEpoch(), p.FrameCount())
		}
	}

	srv := &http.Server{
		Addr:         cfg.Addr,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	go func() {
		log.Printf("lsdc: listening on %s (dev=%v)", cfg.Addr, cfg.Dev)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("lsdc: server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("lsdc: shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	srv.Shutdown(shutdownCtx) //nolint:errcheck
}
