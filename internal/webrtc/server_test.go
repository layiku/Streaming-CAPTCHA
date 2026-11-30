package webrtc

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lsdc/lsdc/internal/config"
	"github.com/lsdc/lsdc/internal/metrics"
	"github.com/lsdc/lsdc/internal/pool"
	"github.com/lsdc/lsdc/internal/session"
	"github.com/lsdc/lsdc/internal/validator"
)

const testPoolDir = "../../testdata/pool"

// newTestServer builds a minimal Server for unit tests.
// It uses testdata/pool and skips the test if the pool is unavailable.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	naluPool, err := pool.Load(testPoolDir)
	if err != nil {
		t.Skipf("testdata/pool not available: %v", err)
	}
	hc := pool.NewHotColdPool(naluPool)
	t.Cleanup(func() { hc.Close() })

	cfg := &config.Config{
		Dev:               true,
		MaxSessions:       5,
		SessionTTL:        30 * time.Second,
		RateLimitPerMin:   3,
		DCMsgRateLimit:    10,
		ToleranceFrames:   2,
		BehaviorThreshold: 0.70,
		ConsoleSecret:     []byte("test-secret-padded-to-32-bytes!!"),
	}
	sessStore := session.NewStore(cfg.MaxSessions, cfg.SessionTTL)
	t.Cleanup(func() { sessStore.Close() })
	nonces := session.NewNonces(cfg.SessionTTL)
	t.Cleanup(func() { nonces.Close() })
	m := metrics.NewCollector()
	v := validator.New(cfg, NewPoolReaderAdapter(hc), nonces, m)
	return New(cfg, hc, sessStore, nonces, v, m)
}

// ─── OfferHandler pre-pion error paths ───────────────────────────────────────

func TestOfferHandler_WrongMethod(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/offer", nil)
	w := httptest.NewRecorder()
	// OfferHandler itself does not check the method; the router does.
	// Verify the handler at least responds (does not panic on GET).
	srv.OfferHandler(w, req)
	// GET with empty body → JSON decode error → 400 (rate limit not yet hit).
	if w.Code != http.StatusBadRequest {
		t.Errorf("GET /offer: status = %d, want 400", w.Code)
	}
}

func TestOfferHandler_EmptyBody(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/offer", strings.NewReader(""))
	w := httptest.NewRecorder()
	srv.OfferHandler(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestOfferHandler_MalformedJSON(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/offer", strings.NewReader(`{bad json`))
	w := httptest.NewRecorder()
	srv.OfferHandler(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestOfferHandler_MissingSDPField(t *testing.T) {
	srv := newTestServer(t)
	// Valid JSON but missing required SDP fields — pion will reject during SetRemoteDescription.
	req := httptest.NewRequest(http.MethodPost, "/offer", strings.NewReader(`{"type":"offer"}`))
	w := httptest.NewRecorder()
	srv.OfferHandler(w, req)
	// Missing SDP data → pion returns an error → handler returns 5xx or 4xx.
	// Assert it is not 200.
	if w.Code == http.StatusOK {
		t.Errorf("expected non-200 for offer with missing SDP, got 200")
	}
}

func TestOfferHandler_RateLimited(t *testing.T) {
	srv := newTestServer(t) // RateLimitPerMin = 3

	// Exhaust the rate limit with requests that fail before pion (malformed JSON).
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/offer", strings.NewReader(`{bad`))
		req.RemoteAddr = "10.0.0.1:1234"
		w := httptest.NewRecorder()
		srv.OfferHandler(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("request %d: expected 400, got %d", i+1, w.Code)
		}
	}

	// 4th request from same IP must be rate-limited.
	req := httptest.NewRequest(http.MethodPost, "/offer", strings.NewReader(`{bad`))
	req.RemoteAddr = "10.0.0.1:1234"
	w := httptest.NewRecorder()
	srv.OfferHandler(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("4th request: status = %d, want 429", w.Code)
	}
}

func TestOfferHandler_RateLimit_PerIP(t *testing.T) {
	srv := newTestServer(t) // RateLimitPerMin = 3

	// Exhaust rate limit for IP A.
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/offer", strings.NewReader(`{bad`))
		req.RemoteAddr = "10.0.0.2:9999"
		w := httptest.NewRecorder()
		srv.OfferHandler(w, req)
	}

	// IP B must still be allowed (not affected by IP A's limit).
	req := httptest.NewRequest(http.MethodPost, "/offer", strings.NewReader(`{bad`))
	req.RemoteAddr = "10.0.0.3:9999"
	w := httptest.NewRecorder()
	srv.OfferHandler(w, req)
	if w.Code == http.StatusTooManyRequests {
		t.Errorf("IP B should not be rate-limited by IP A's exhaustion")
	}
}

// ─── OverrideRTT ─────────────────────────────────────────────────────────────

func TestServer_OverrideRTT(t *testing.T) {
	srv := newTestServer(t)

	if srv.testRTT.Load() != 0 {
		t.Error("initial testRTT should be 0")
	}
	srv.OverrideRTT(300)
	if srv.testRTT.Load() != 300 {
		t.Errorf("testRTT = %d, want 300", srv.testRTT.Load())
	}
	srv.OverrideRTT(0)
	if srv.testRTT.Load() != 0 {
		t.Errorf("testRTT = %d, want 0 after reset", srv.testRTT.Load())
	}
}
