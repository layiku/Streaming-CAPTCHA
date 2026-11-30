package health

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
)

// Handler serves /healthz and /readyz endpoints.
type Handler struct {
	ready atomic.Bool
}

// New returns a Handler with readiness initially false.
func New() *Handler { return &Handler{} }

// SetReady marks the server as ready (or not ready) to serve traffic.
func (h *Handler) SetReady(v bool) { h.ready.Store(v) }

// Healthz handles GET /healthz — liveness probe, always 200.
func (h *Handler) Healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"}) //nolint:errcheck
}

// Readyz handles GET /readyz — readiness probe.
// Returns 200 when ready, 503 when not.
func (h *Handler) Readyz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if h.ready.Load() {
		json.NewEncoder(w).Encode(map[string]string{"status": "ready"}) //nolint:errcheck
		return
	}
	w.WriteHeader(http.StatusServiceUnavailable)
	json.NewEncoder(w).Encode(map[string]string{ //nolint:errcheck
		"status": "not ready",
		"reason": "pool not loaded",
	})
}
