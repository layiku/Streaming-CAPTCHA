// Package auth implements admin console authentication and session management.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/lsdc/lsdc/internal/console/audit"
	"github.com/lsdc/lsdc/internal/console/store"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookieName = "lsdc_session"
	csrfCookieName    = "csrf"
	sessionTTL        = 30 * time.Minute
	lockoutThreshold  = 5
	lockoutDuration   = 15 * time.Minute
)

// contextKey is used to carry the ConsoleSession through request context.
type contextKey struct{}

// ConsoleSession represents an authenticated admin session.
type ConsoleSession struct {
	Token     string
	UserID    string
	Username  string
	Role      string
	CSRFToken string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// Handler provides HTTP handlers and middleware for console auth.
type Handler struct {
	st      *store.Store
	al      *audit.Log
	secret  []byte
	cost    int
	devMode bool

	mu       sync.RWMutex
	sessions map[string]*ConsoleSession // token → session
}

// New creates an auth Handler.
func New(st *store.Store, al *audit.Log, secret []byte, cost int, devMode bool) *Handler {
	if cost < 12 {
		cost = 12
	}
	return &Handler{
		st:       st,
		al:       al,
		secret:   secret,
		cost:     cost,
		devMode:  devMode,
		sessions: make(map[string]*ConsoleSession),
	}
}

// LoginHandler handles POST /console/login.
func (h *Handler) LoginHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON")
			return
		}

		ip := remoteIP(r)

		user, err := h.st.GetByUsername(req.Username)
		if err != nil {
			h.al.Append(audit.Entry{
				Actor: req.Username, Action: "login_fail",
				Result: "user_not_found", RemoteIP: ip,
			})
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid credentials")
			return
		}

		// Lockout check.
		if user.LockedUntil != nil && time.Now().Before(*user.LockedUntil) {
			retryAfter := time.Until(*user.LockedUntil).Seconds()
			h.al.Append(audit.Entry{
				Actor: req.Username, Action: "login_fail",
				Result: "account_locked", RemoteIP: ip,
				Details: map[string]any{"retryAfter": int(retryAfter)},
			})
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			json.NewEncoder(w).Encode(map[string]any{
				"error": "account_locked", "retryAfter": int(retryAfter),
			})
			return
		}

		if user.Disabled {
			writeError(w, http.StatusUnauthorized, "unauthorized", "account disabled")
			return
		}

		// bcrypt verify.
		if err := bcrypt.CompareHashAndPassword([]byte(user.BcryptHash), []byte(req.Password)); err != nil {
			count, _ := h.st.IncrementFailCount(user.ID)
			if count >= lockoutThreshold {
				until := time.Now().Add(lockoutDuration)
				h.st.LockUntil(user.ID, until)
				h.al.Append(audit.Entry{
					Actor: req.Username, Action: "account_locked",
					Result: "locked", RemoteIP: ip,
				})
			} else {
				h.al.Append(audit.Entry{
					Actor: req.Username, Action: "login_fail",
					Result: "bad_password", RemoteIP: ip,
				})
			}
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid credentials")
			return
		}

		// Successful login — reset fail counter, create session.
		h.st.ResetFailCount(user.ID)

		sess, err := h.newSession(user)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "session error")
			return
		}

		h.al.Append(audit.Entry{
			Actor: req.Username, Action: "login",
			Result: "success", RemoteIP: ip,
		})

		h.setCookies(w, sess)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]any{
			"message":   "ok",
			"csrf":      sess.CSRFToken,
			"role":      sess.Role,
			"expiresAt": sess.ExpiresAt.Unix(),
		})
	}
}

// LogoutHandler handles POST /console/logout.
func (h *Handler) LogoutHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := SessionFromContext(r.Context())
		if sess != nil {
			h.al.Append(audit.Entry{
				Actor: sess.Username, Action: "logout",
				Result: "success", RemoteIP: remoteIP(r),
			})
			h.deleteSession(sess.Token)
		}
		h.clearCookies(w)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]string{"message": "logged out"})
	}
}

// Middleware validates session cookie and CSRF on state-changing requests.
func (h *Handler) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || !h.verifySignedToken(cookie.Value) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}

		rawToken := h.unsignToken(cookie.Value)
		sess := h.getSession(rawToken)
		if sess == nil || time.Now().After(sess.ExpiresAt) {
			if sess != nil {
				h.deleteSession(rawToken)
			}
			h.clearCookies(w)
			writeError(w, http.StatusUnauthorized, "unauthorized", "session expired")
			return
		}

		// CSRF check for state-changing methods.
		if isStateful(r.Method) {
			csrfHeader := r.Header.Get("X-CSRF-Token")
			if csrfHeader == "" || csrfHeader != sess.CSRFToken {
				writeError(w, http.StatusForbidden, "csrf_invalid", "CSRF token invalid or missing")
				return
			}
		}

		// Slide session TTL.
		h.mu.Lock()
		sess.ExpiresAt = time.Now().Add(sessionTTL)
		h.mu.Unlock()
		h.setCookies(w, sess)

		ctx := context.WithValue(r.Context(), contextKey{}, sess)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireRole returns middleware that enforces a minimum role.
// Roles: "admin" < "superadmin"
func (h *Handler) RequireRole(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sess := SessionFromContext(r.Context())
			if sess == nil {
				writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
				return
			}
			if !roleAtLeast(sess.Role, role) {
				writeError(w, http.StatusForbidden, "forbidden", "insufficient role")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SessionFromContext extracts the ConsoleSession from a request context.
func SessionFromContext(ctx context.Context) *ConsoleSession {
	s, _ := ctx.Value(contextKey{}).(*ConsoleSession)
	return s
}

// WithSession injects sess into ctx using the package-private context key.
// Intended for use in tests that call handlers directly without middleware.
func WithSession(ctx context.Context, sess *ConsoleSession) context.Context {
	return context.WithValue(ctx, contextKey{}, sess)
}

// ─── private ───────────────────────────────────────────────────────────────

func (h *Handler) newSession(user *store.AdminUser) (*ConsoleSession, error) {
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, err
	}
	csrfBytes := make([]byte, 32)
	if _, err := rand.Read(csrfBytes); err != nil {
		return nil, err
	}
	rawToken := base64.URLEncoding.EncodeToString(tokenBytes)
	csrfToken := hex.EncodeToString(csrfBytes)

	now := time.Now()
	sess := &ConsoleSession{
		Token:     rawToken,
		UserID:    user.ID,
		Username:  user.Username,
		Role:      user.Role,
		CSRFToken: csrfToken,
		CreatedAt: now,
		ExpiresAt: now.Add(sessionTTL),
	}

	h.mu.Lock()
	h.sessions[rawToken] = sess
	h.mu.Unlock()
	return sess, nil
}

func (h *Handler) getSession(rawToken string) *ConsoleSession {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.sessions[rawToken]
}

func (h *Handler) deleteSession(rawToken string) {
	h.mu.Lock()
	delete(h.sessions, rawToken)
	h.mu.Unlock()
}

// signToken appends an HMAC-SHA256 signature: "<token>.<sig_hex>".
func (h *Handler) signToken(rawToken string) string {
	mac := hmac.New(sha256.New, h.secret)
	mac.Write([]byte(rawToken))
	sig := hex.EncodeToString(mac.Sum(nil))
	return rawToken + "." + sig
}

func (h *Handler) verifySignedToken(signed string) bool {
	raw := h.unsignToken(signed)
	if raw == "" {
		return false
	}
	expected := h.signToken(raw)
	return hmac.Equal([]byte(signed), []byte(expected))
}

func (h *Handler) unsignToken(signed string) string {
	// Format: "<rawToken>.<sigHex>" where sigHex is 64 chars.
	if len(signed) < 65 {
		return ""
	}
	// rawToken ends at len(signed)-65 (dot + 64 hex chars).
	sep := len(signed) - 65
	if signed[sep] != '.' {
		return ""
	}
	return signed[:sep]
}

func (h *Handler) setCookies(w http.ResponseWriter, sess *ConsoleSession) {
	signed := h.signToken(sess.Token)
	maxAge := int(time.Until(sess.ExpiresAt).Seconds())

	sessionCookie := &http.Cookie{
		Name:     sessionCookieName,
		Value:    signed,
		Path:     "/console",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAge,
	}
	if !h.devMode {
		sessionCookie.Secure = true
	}
	http.SetCookie(w, sessionCookie)

	// CSRF double-submit cookie (not HttpOnly — client reads it).
	csrfCookie := &http.Cookie{
		Name:     csrfCookieName,
		Value:    sess.CSRFToken,
		Path:     "/console",
		HttpOnly: false,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAge,
	}
	http.SetCookie(w, csrfCookie)

	// Also send in header for easy client access.
	w.Header().Set("X-CSRF-Token", sess.CSRFToken)
}

func (h *Handler) clearCookies(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "", Path: "/console", MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: csrfCookieName, Value: "", Path: "/console", MaxAge: -1})
}

// ─── helpers ───────────────────────────────────────────────────────────────

func isStateful(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
		return true
	}
	return false
}

func roleAtLeast(have, want string) bool {
	rank := map[string]int{"admin": 1, "superadmin": 2}
	return rank[have] >= rank[want]
}

func remoteIP(r *http.Request) string {
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		return ip
	}
	return r.RemoteAddr
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": code, "message": msg})
}

// BcryptCost returns the configured bcrypt cost.
func (h *Handler) BcryptCost() int { return h.cost }

// HashPassword hashes a plaintext password using the configured cost.
func (h *Handler) HashPassword(plaintext string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plaintext), h.cost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}
