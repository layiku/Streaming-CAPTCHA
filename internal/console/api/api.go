// Package api implements the /console/api/* REST handlers.
package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lsdc/lsdc/internal/config"
	"github.com/lsdc/lsdc/internal/console/audit"
	"github.com/lsdc/lsdc/internal/console/auth"
	"github.com/lsdc/lsdc/internal/console/store"
	"github.com/lsdc/lsdc/internal/console/ws"
	"github.com/lsdc/lsdc/internal/metrics"
	"github.com/lsdc/lsdc/internal/pool"
	sessstore "github.com/lsdc/lsdc/internal/session"
)

// Handler registers all /console/api/* routes.
type Handler struct {
	auth     *auth.Handler
	sessions *sessstore.Store
	hotcold  *pool.HotColdPool
	cfg      *config.Config
	metrics  *metrics.MetricsCollector
	admins   *store.Store
	audit    *audit.Log
	ws       *ws.Broadcaster
}

// New creates the API handler.
func New(
	a *auth.Handler,
	sess *sessstore.Store,
	hc *pool.HotColdPool,
	cfg *config.Config,
	m *metrics.MetricsCollector,
	admins *store.Store,
	al *audit.Log,
	wsb *ws.Broadcaster,
) *Handler {
	return &Handler{
		auth:     a,
		sessions: sess,
		hotcold:  hc,
		cfg:      cfg,
		metrics:  m,
		admins:   admins,
		audit:    al,
		ws:       wsb,
	}
}

// RegisterRoutes mounts all /console/* routes onto mux.
// auth.Middleware is applied to all /console/api/* routes.
// auth.LoginHandler and auth.LogoutHandler are mounted at /console/login and /console/logout.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	// Public auth endpoints.
	mux.HandleFunc("POST /console/login", h.auth.LoginHandler())
	mux.HandleFunc("POST /console/logout", chain(h.auth.Middleware)(http.HandlerFunc(h.auth.LogoutHandler())).ServeHTTP)

	// WebSocket (session required, no CSRF since GET).
	mux.Handle("GET /console/ws", h.auth.Middleware(http.HandlerFunc(h.ws.ServeWS)))

	// All /console/api/* require auth middleware.
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /dashboard", h.dashboard)
	apiMux.HandleFunc("GET /sessions", h.listSessions)
	apiMux.HandleFunc("GET /sessions/{id}", h.getSession)
	apiMux.HandleFunc("POST /sessions/{id}/terminate", h.terminateSession)
	apiMux.HandleFunc("GET /metrics", h.getMetrics)
	apiMux.HandleFunc("GET /pool", h.getPool)
	apiMux.HandleFunc("POST /pool/swap", h.swapPool)
	apiMux.HandleFunc("GET /config", h.getConfig)
	apiMux.HandleFunc("PUT /config", h.putConfig)
	apiMux.HandleFunc("GET /audit-log", h.getAuditLog)
	apiMux.HandleFunc("GET /admins", h.listAdmins)
	apiMux.HandleFunc("POST /admins", h.createAdmin)
	apiMux.HandleFunc("PUT /admins/{id}/disable", h.disableAdmin)
	apiMux.HandleFunc("PUT /admins/{id}/reset-password", h.resetPassword)

	// Strip /console/api prefix before delegating to apiMux.
	mux.Handle("/console/api/", h.auth.Middleware(http.StripPrefix("/console/api", apiMux)))
}

// ─── Dashboard ──────────────────────────────────────────────────────────────

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	snap := h.metrics.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"activeSessions":    snap.ActiveSessions,
		"validationsPerSec": snap.PassRate + snap.FailRate + snap.EscalateRate,
		"passRate":          snap.PassRate,
		"poolEpoch":         snap.PoolEpoch,
		"timestamp":         snap.Timestamp,
	})
}

// ─── Sessions ───────────────────────────────────────────────────────────────

func (h *Handler) listSessions(w http.ResponseWriter, r *http.Request) {
	all := h.sessions.List()
	type sessionView struct {
		ID        string `json:"id"`
		ClientIP  string `json:"clientIP"`
		CreatedAt int64  `json:"createdAt"`
		ExpiresAt int64  `json:"expiresAt"`
		PoolEpoch uint64 `json:"poolEpoch"`
		State     string `json:"state"`
	}
	views := make([]sessionView, 0, len(all))
	for _, s := range all {
		views = append(views, sessionView{
			ID:        s.ID,
			ClientIP:  s.ClientIP,
			CreatedAt: s.CreatedAt.Unix(),
			ExpiresAt: s.ExpiresAt.Unix(),
			PoolEpoch: s.PoolEpoch,
			State:     string(s.State),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": views, "total": len(views)})
}

func (h *Handler) getSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s, err := h.sessions.Get(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":        s.ID,
		"clientIP":  s.ClientIP,
		"createdAt": s.CreatedAt.Unix(),
		"expiresAt": s.ExpiresAt.Unix(),
		"poolEpoch": s.PoolEpoch,
		"state":     string(s.State),
	})
}

func (h *Handler) terminateSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess := auth.SessionFromContext(r.Context())
	if err := h.sessions.ForceTerminate(id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	actor := ""
	if sess != nil {
		actor = sess.Username
	}
	h.audit.Append(audit.Entry{
		Actor: actor, Action: "session_terminate",
		Target: id, Result: "success", RemoteIP: remoteIP(r),
	})
	h.ws.Broadcast(map[string]any{
		"type": "session_terminated",
		"data": map[string]any{"sessionID": id, "actor": actor, "timestamp": time.Now().UnixMilli()},
	})
	writeJSON(w, http.StatusOK, map[string]bool{"terminated": true})
}

// ─── Metrics ────────────────────────────────────────────────────────────────

func (h *Handler) getMetrics(w http.ResponseWriter, r *http.Request) {
	snap := h.metrics.Snapshot()
	writeJSON(w, http.StatusOK, snap)
}

// ─── Pool ────────────────────────────────────────────────────────────────────

func (h *Handler) getPool(w http.ResponseWriter, r *http.Request) {
	p, release := h.hotcold.Acquire()
	defer release()
	writeJSON(w, http.StatusOK, map[string]any{
		"epoch":       h.hotcold.CurrentEpoch(),
		"path":        h.cfg.PoolPath,
		"frameCount":  p.FrameCount(),
		"swapPending": false,
	})
}

func (h *Handler) swapPool(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NewPoolPath string `json:"newPoolPath"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON")
		return
	}
	if req.NewPoolPath == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "newPoolPath required")
		return
	}

	sess := auth.SessionFromContext(r.Context())
	actor := ""
	if sess != nil {
		actor = sess.Username
	}

	currentEpoch := h.hotcold.CurrentEpoch()
	if err := h.hotcold.RequestSwap(req.NewPoolPath); err != nil {
		writeError(w, http.StatusConflict, "conflict", "swap already in progress")
		return
	}
	newEpoch := h.hotcold.CurrentEpoch()
	h.metrics.RecordPoolSwap(newEpoch)

	h.audit.Append(audit.Entry{
		Actor: actor, Action: "pool_swap",
		Result: "success", RemoteIP: remoteIP(r),
		Details: map[string]any{"oldEpoch": currentEpoch, "newEpoch": newEpoch, "path": req.NewPoolPath},
	})
	h.ws.Broadcast(map[string]any{
		"type": "pool_swapped",
		"data": map[string]any{"newEpoch": newEpoch, "path": req.NewPoolPath, "timestamp": time.Now().UnixMilli()},
	})
	writeJSON(w, http.StatusAccepted, map[string]any{"message": "swap enqueued", "currentEpoch": currentEpoch})
}

// ─── Config ──────────────────────────────────────────────────────────────────

func (h *Handler) getConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"addr":            h.cfg.Addr,
		"poolPath":        h.cfg.PoolPath,
		"dev":             h.cfg.Dev,
		"toleranceFrames": h.cfg.ToleranceFrames,
		"maxSessions":     h.cfg.MaxSessions,
		"sessionTTL":      h.cfg.SessionTTL.String(),
	})
}

func (h *Handler) putConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ToleranceFrames *int    `json:"toleranceFrames,omitempty"`
		MaxSessions     *int    `json:"maxSessions,omitempty"`
		SessionTTL      *string `json:"sessionTTL,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON")
		return
	}

	sess := auth.SessionFromContext(r.Context())
	actor := ""
	if sess != nil {
		actor = sess.Username
	}
	diff := map[string]any{}

	if req.ToleranceFrames != nil {
		if *req.ToleranceFrames < 0 || *req.ToleranceFrames > 10 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "toleranceFrames must be 0..10")
			return
		}
		diff["toleranceFrames"] = map[string]any{"old": h.cfg.ToleranceFrames, "new": *req.ToleranceFrames}
		h.cfg.ToleranceFrames = *req.ToleranceFrames
	}
	if req.MaxSessions != nil {
		if *req.MaxSessions < 1 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "maxSessions must be >= 1")
			return
		}
		diff["maxSessions"] = map[string]any{"old": h.cfg.MaxSessions, "new": *req.MaxSessions}
		h.cfg.MaxSessions = *req.MaxSessions
	}
	if req.SessionTTL != nil {
		d, err := time.ParseDuration(*req.SessionTTL)
		if err != nil || d <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid sessionTTL duration")
			return
		}
		diff["sessionTTL"] = map[string]any{"old": h.cfg.SessionTTL.String(), "new": d.String()}
		h.cfg.SessionTTL = d
	}

	if len(diff) > 0 {
		h.audit.Append(audit.Entry{
			Actor: actor, Action: "config_change",
			Result: "success", RemoteIP: remoteIP(r),
			Details: diff,
		})
		h.ws.Broadcast(map[string]any{
			"type": "config_changed",
			"data": map[string]any{"diff": diff, "actor": actor, "timestamp": time.Now().UnixMilli()},
		})
	}
	h.getConfig(w, r)
}

// ─── Audit log ───────────────────────────────────────────────────────────────

func (h *Handler) getAuditLog(w http.ResponseWriter, r *http.Request) {
	limit := 50
	offset := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}

	recent := h.audit.Recent(limit + offset)
	if offset >= len(recent) {
		recent = nil
	} else {
		recent = recent[offset:]
	}
	if len(recent) > limit {
		recent = recent[:limit]
	}

	type entryView struct {
		Timestamp string         `json:"timestamp"`
		Actor     string         `json:"actor"`
		Action    string         `json:"action"`
		Target    string         `json:"target"`
		Result    string         `json:"result"`
		RemoteIP  string         `json:"remoteIP"`
		Details   map[string]any `json:"details,omitempty"`
	}
	views := make([]entryView, 0, len(recent))
	for _, e := range recent {
		views = append(views, entryView{
			Timestamp: e.Timestamp.UTC().Format(time.RFC3339Nano),
			Actor:     e.Actor,
			Action:    e.Action,
			Target:    e.Target,
			Result:    e.Result,
			RemoteIP:  e.RemoteIP,
			Details:   e.Details,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": views, "total": len(views)})
}

// ─── Admins ──────────────────────────────────────────────────────────────────

func (h *Handler) listAdmins(w http.ResponseWriter, r *http.Request) {
	superadminMiddleware := h.auth.RequireRole("superadmin")
	superadminMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		users, _ := h.admins.List()
		type view struct {
			ID        string  `json:"id"`
			Username  string  `json:"username"`
			Role      string  `json:"role"`
			Disabled  bool    `json:"disabled"`
			Locked    bool    `json:"locked"`
			CreatedAt string  `json:"createdAt"`
		}
		views := make([]view, 0, len(users))
		for _, u := range users {
			locked := u.LockedUntil != nil && time.Now().Before(*u.LockedUntil)
			views = append(views, view{
				ID:        u.ID,
				Username:  u.Username,
				Role:      u.Role,
				Disabled:  u.Disabled,
				Locked:    locked,
				CreatedAt: u.CreatedAt.UTC().Format(time.RFC3339),
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"admins": views})
	})).ServeHTTP(w, r)
}

func (h *Handler) createAdmin(w http.ResponseWriter, r *http.Request) {
	superadminMiddleware := h.auth.RequireRole("superadmin")
	superadminMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
			Role     string `json:"role"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON")
			return
		}
		if req.Username == "" || req.Password == "" {
			writeError(w, http.StatusBadRequest, "bad_request", "username and password required")
			return
		}
		if req.Role != "admin" && req.Role != "superadmin" {
			req.Role = "admin"
		}

		hash, err := h.auth.HashPassword(req.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "password hash failed")
			return
		}
		user, err := h.admins.Create(req.Username, hash, req.Role)
		if err != nil {
			writeError(w, http.StatusConflict, "conflict", err.Error())
			return
		}

		sess := auth.SessionFromContext(r.Context())
		actor := ""
		if sess != nil {
			actor = sess.Username
		}
		h.audit.Append(audit.Entry{
			Actor: actor, Action: "admin_created",
			Target: user.Username, Result: "success", RemoteIP: remoteIP(r),
		})
		h.ws.Broadcast(map[string]any{
			"type": "admin_event",
			"data": map[string]any{"action": "created", "target": user.Username, "actor": actor, "timestamp": time.Now().UnixMilli()},
		})
		writeJSON(w, http.StatusCreated, map[string]any{
			"id": user.ID, "username": user.Username, "role": user.Role,
		})
	})).ServeHTTP(w, r)
}

func (h *Handler) disableAdmin(w http.ResponseWriter, r *http.Request) {
	superadminMiddleware := h.auth.RequireRole("superadmin")
	superadminMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if err := h.admins.Disable(id); err != nil {
			writeError(w, http.StatusNotFound, "not_found", "admin not found")
			return
		}
		sess := auth.SessionFromContext(r.Context())
		actor := ""
		if sess != nil {
			actor = sess.Username
		}
		h.audit.Append(audit.Entry{
			Actor: actor, Action: "admin_updated",
			Target: id, Result: "success", RemoteIP: remoteIP(r),
			Details: map[string]any{"action": "disabled"},
		})
		writeJSON(w, http.StatusOK, map[string]bool{"disabled": true})
	})).ServeHTTP(w, r)
}

func (h *Handler) resetPassword(w http.ResponseWriter, r *http.Request) {
	superadminMiddleware := h.auth.RequireRole("superadmin")
	superadminMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var req struct {
			NewPassword string `json:"newPassword"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON")
			return
		}
		if req.NewPassword == "" {
			writeError(w, http.StatusBadRequest, "bad_request", "newPassword required")
			return
		}
		hash, err := h.auth.HashPassword(req.NewPassword)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "hash failed")
			return
		}
		if err := h.admins.UpdatePassword(id, hash); err != nil {
			writeError(w, http.StatusNotFound, "not_found", "admin not found")
			return
		}
		sess := auth.SessionFromContext(r.Context())
		actor := ""
		if sess != nil {
			actor = sess.Username
		}
		h.audit.Append(audit.Entry{
			Actor: actor, Action: "admin_updated",
			Target: id, Result: "success", RemoteIP: remoteIP(r),
			Details: map[string]any{"action": "password_reset"},
		})
		writeJSON(w, http.StatusOK, map[string]bool{"updated": true})
	})).ServeHTTP(w, r)
}

// ─── helpers ─────────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": code, "message": msg})
}

func remoteIP(r *http.Request) string {
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		return strings.Split(ip, ",")[0]
	}
	return r.RemoteAddr
}

func chain(middlewares ...func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		for i := len(middlewares) - 1; i >= 0; i-- {
			next = middlewares[i](next)
		}
		return next
	}
}
