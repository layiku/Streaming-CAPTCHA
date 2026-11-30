package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lsdc/lsdc/internal/console/api"
	"github.com/lsdc/lsdc/internal/console/audit"
	"github.com/lsdc/lsdc/internal/console/auth"
	"github.com/lsdc/lsdc/internal/console/store"
	"github.com/lsdc/lsdc/internal/console/ws"
	"github.com/lsdc/lsdc/internal/config"
	"github.com/lsdc/lsdc/internal/metrics"
	"github.com/lsdc/lsdc/internal/pool"
	"github.com/lsdc/lsdc/internal/session"
)

// ─── shared test environment ─────────────────────────────────────────────────

const testPoolDir = "../../../testdata/pool"

type apiEnv struct {
	srv         *httptest.Server
	superCookie string // superadmin session cookie value
	superCSRF   string
	adminCookie string // admin role session cookie value
	adminCSRF   string
	admins      *store.Store
	al          *audit.Log
	cfg         *config.Config
	sessStore   *session.Store
}

var env *apiEnv

func TestMain(m *testing.M) {
	e, cleanup, err := setupEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "api_test: setup: %v\n", err)
		os.Exit(1)
	}
	env = e
	code := m.Run()
	cleanup()
	os.Exit(code)
}

func setupEnv() (*apiEnv, func(), error) {
	dir, err := os.MkdirTemp("", "api_test_*")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }

	// Store & audit.
	st, err := store.New(filepath.Join(dir, "admins.json"))
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	al, err := audit.New(filepath.Join(dir, "audit.log"))
	if err != nil {
		cleanup()
		return nil, nil, err
	}

	secret := []byte("test-secret-padded-to-32-bytes!!")
	ah := auth.New(st, al, secret, 12, true /*devMode*/)

	// Create superadmin and admin users.
	superHash, err := ah.HashPassword("superpass")
	if err != nil {
		cleanup(); return nil, nil, err
	}
	adminHash, err := ah.HashPassword("adminpass")
	if err != nil {
		cleanup(); return nil, nil, err
	}
	if _, err := st.Create("superadmin", superHash, "superadmin"); err != nil {
		cleanup(); return nil, nil, err
	}
	if _, err := st.Create("admin", adminHash, "admin"); err != nil {
		cleanup(); return nil, nil, err
	}

	// Pool + dependencies.
	naluPool, err := pool.Load(testPoolDir)
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("testdata/pool not available: %w", err)
	}
	hc := pool.NewHotColdPool(naluPool)
	cfg := &config.Config{
		Addr:            "127.0.0.1:0",
		PoolPath:        testPoolDir,
		Dev:             true,
		MaxSessions:     100,
		SessionTTL:      30 * time.Second,
		ToleranceFrames: 2,
	}
	sessStore := session.NewStore(cfg.MaxSessions, cfg.SessionTTL)
	m := metrics.NewCollector()
	wsb := ws.New(ah)

	h := api.New(ah, sessStore, hc, cfg, m, st, al, wsb)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)

	// Login superadmin.
	superCookie, superCSRF, err := doLogin(srv.URL, "superadmin", "superpass")
	if err != nil {
		srv.Close(); hc.Close(); sessStore.Close(); al.Close(); cleanup()
		return nil, nil, fmt.Errorf("superadmin login: %w", err)
	}
	// Login admin.
	adminCookie, adminCSRF, err := doLogin(srv.URL, "admin", "adminpass")
	if err != nil {
		srv.Close(); hc.Close(); sessStore.Close(); al.Close(); cleanup()
		return nil, nil, fmt.Errorf("admin login: %w", err)
	}

	fullCleanup := func() {
		srv.Close()
		hc.Close()
		sessStore.Close()
		al.Close()
		cleanup()
	}
	return &apiEnv{
		srv:         srv,
		superCookie: superCookie,
		superCSRF:   superCSRF,
		adminCookie: adminCookie,
		adminCSRF:   adminCSRF,
		admins:      st,
		al:          al,
		cfg:         cfg,
		sessStore:   sessStore,
	}, fullCleanup, nil
}

// doLogin posts credentials and returns (sessionCookie, csrfToken, error).
func doLogin(baseURL, username, password string) (string, string, error) {
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	resp, err := http.Post(baseURL+"/console/login", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("login status %d", resp.StatusCode)
	}
	var loginResp struct {
		CSRF string `json:"csrf"`
	}
	json.NewDecoder(resp.Body).Decode(&loginResp)

	for _, c := range resp.Cookies() {
		if c.Name == "lsdc_session" {
			return c.Name + "=" + c.Value, loginResp.CSRF, nil
		}
	}
	return "", "", fmt.Errorf("session cookie not found")
}

// ─── request helpers ──────────────────────────────────────────────────────────

func apiReq(t *testing.T, method, path, cookie, csrf, body string) *http.Response {
	t.Helper()
	var reqBody *strings.Reader
	if body != "" {
		reqBody = strings.NewReader(body)
	} else {
		reqBody = strings.NewReader("")
	}
	req, err := http.NewRequest(method, env.srv.URL+"/console/api"+path, reqBody)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Cookie", cookie)
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	return resp
}

func decodeJSON(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	var v map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	return v
}

// ─── tests ───────────────────────────────────────────────────────────────────

func TestAPI_Dashboard(t *testing.T) {
	resp := apiReq(t, "GET", "/dashboard", env.superCookie, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	for _, key := range []string{"activeSessions", "passRate", "poolEpoch", "timestamp"} {
		if _, ok := body[key]; !ok {
			t.Errorf("missing key %q in dashboard response", key)
		}
	}
}

func TestAPI_GetConfig(t *testing.T) {
	resp := apiReq(t, "GET", "/config", env.superCookie, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	for _, key := range []string{"toleranceFrames", "maxSessions", "sessionTTL"} {
		if _, ok := body[key]; !ok {
			t.Errorf("missing key %q in config response", key)
		}
	}
}

func TestAPI_PutConfig_Valid(t *testing.T) {
	resp := apiReq(t, "PUT", "/config", env.superCookie, env.superCSRF,
		`{"toleranceFrames":3}`)
	if resp.StatusCode != http.StatusOK {
		body := decodeJSON(t, resp)
		t.Fatalf("status = %d, want 200; body = %v", resp.StatusCode, body)
	}
	body := decodeJSON(t, resp)
	if v, _ := body["toleranceFrames"].(float64); int(v) != 3 {
		t.Errorf("toleranceFrames = %v, want 3", body["toleranceFrames"])
	}
	// Restore.
	apiReq(t, "PUT", "/config", env.superCookie, env.superCSRF, `{"toleranceFrames":2}`)
}

func TestAPI_PutConfig_InvalidTolerance(t *testing.T) {
	resp := apiReq(t, "PUT", "/config", env.superCookie, env.superCSRF,
		`{"toleranceFrames":-1}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	if body["error"] != "validation_error" {
		t.Errorf("error = %v, want validation_error", body["error"])
	}
}

func TestAPI_PutConfig_InvalidMaxSessions(t *testing.T) {
	resp := apiReq(t, "PUT", "/config", env.superCookie, env.superCSRF,
		`{"maxSessions":0}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
}

func TestAPI_PutConfig_InvalidSessionTTL(t *testing.T) {
	resp := apiReq(t, "PUT", "/config", env.superCookie, env.superCSRF,
		`{"sessionTTL":"notaduration"}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
}

func TestAPI_GetMetrics(t *testing.T) {
	resp := apiReq(t, "GET", "/metrics", env.superCookie, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAPI_GetPool(t *testing.T) {
	resp := apiReq(t, "GET", "/pool", env.superCookie, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	for _, key := range []string{"epoch", "frameCount"} {
		if _, ok := body[key]; !ok {
			t.Errorf("missing key %q in pool response", key)
		}
	}
}

func TestAPI_ListSessions(t *testing.T) {
	resp := apiReq(t, "GET", "/sessions", env.superCookie, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	if _, ok := body["sessions"]; !ok {
		t.Error("missing sessions key")
	}
}

func TestAPI_GetSession_NotFound(t *testing.T) {
	resp := apiReq(t, "GET", "/sessions/nonexistent-id", env.superCookie, "", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAPI_GetAuditLog(t *testing.T) {
	// Ensure at least one entry from setup logins.
	resp := apiReq(t, "GET", "/audit-log?limit=10&offset=0", env.superCookie, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	if _, ok := body["entries"]; !ok {
		t.Error("missing entries key")
	}
}

func TestAPI_GetAuditLog_Pagination(t *testing.T) {
	resp := apiReq(t, "GET", "/audit-log?limit=1&offset=0", env.superCookie, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	entries, _ := body["entries"].([]any)
	if len(entries) > 1 {
		t.Errorf("limit=1 returned %d entries", len(entries))
	}
}

func TestAPI_Unauthenticated(t *testing.T) {
	resp := apiReq(t, "GET", "/dashboard", "", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()
}

// ─── Admin management (superadmin required) ───────────────────────────────────

func TestAPI_ListAdmins_AsSuperadmin(t *testing.T) {
	resp := apiReq(t, "GET", "/admins", env.superCookie, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeJSON(t, resp)
	admins, _ := body["admins"].([]any)
	if len(admins) < 2 {
		t.Errorf("admins count = %d, want >= 2 (superadmin + admin pre-created)", len(admins))
	}
}

func TestAPI_ListAdmins_AsAdmin_Forbidden(t *testing.T) {
	resp := apiReq(t, "GET", "/admins", env.adminCookie, "", "")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAPI_CreateAdmin_AsSuperadmin(t *testing.T) {
	body := `{"username":"newuser_create","password":"pass12345","role":"admin"}`
	resp := apiReq(t, "POST", "/admins", env.superCookie, env.superCSRF, body)
	if resp.StatusCode != http.StatusCreated {
		b := decodeJSON(t, resp)
		t.Fatalf("status = %d, want 201; body = %v", resp.StatusCode, b)
	}
	result := decodeJSON(t, resp)
	if result["username"] != "newuser_create" {
		t.Errorf("username = %v, want newuser_create", result["username"])
	}
	if result["role"] != "admin" {
		t.Errorf("role = %v, want admin", result["role"])
	}
}

func TestAPI_CreateAdmin_DuplicateUsername(t *testing.T) {
	body := `{"username":"newuser_dup","password":"pass12345","role":"admin"}`
	apiReq(t, "POST", "/admins", env.superCookie, env.superCSRF, body)
	// Second create with same username.
	resp := apiReq(t, "POST", "/admins", env.superCookie, env.superCSRF, body)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAPI_CreateAdmin_AsAdmin_Forbidden(t *testing.T) {
	body := `{"username":"blocked","password":"pass12345","role":"admin"}`
	resp := apiReq(t, "POST", "/admins", env.adminCookie, env.adminCSRF, body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAPI_DisableAdmin(t *testing.T) {
	// Create a dedicated user to disable.
	createBody := `{"username":"to_disable","password":"pass12345","role":"admin"}`
	createResp := apiReq(t, "POST", "/admins", env.superCookie, env.superCSRF, createBody)
	if createResp.StatusCode != http.StatusCreated {
		t.Skipf("precondition: create user returned %d", createResp.StatusCode)
	}
	created := decodeJSON(t, createResp)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatal("created user has no ID")
	}

	resp := apiReq(t, "PUT", fmt.Sprintf("/admins/%s/disable", id), env.superCookie, env.superCSRF, "")
	if resp.StatusCode != http.StatusOK {
		b := decodeJSON(t, resp)
		t.Fatalf("status = %d, want 200; body = %v", resp.StatusCode, b)
	}
	result := decodeJSON(t, resp)
	if result["disabled"] != true {
		t.Errorf("disabled = %v, want true", result["disabled"])
	}
}

func TestAPI_ResetPassword(t *testing.T) {
	// Create a dedicated user.
	createBody := `{"username":"to_resetpw","password":"oldpass","role":"admin"}`
	createResp := apiReq(t, "POST", "/admins", env.superCookie, env.superCSRF, createBody)
	if createResp.StatusCode != http.StatusCreated {
		t.Skipf("precondition: create user returned %d", createResp.StatusCode)
	}
	created := decodeJSON(t, createResp)
	id, _ := created["id"].(string)

	body := fmt.Sprintf(`{"newPassword":"newpass9876"}`)
	resp := apiReq(t, "PUT", fmt.Sprintf("/admins/%s/reset-password", id), env.superCookie, env.superCSRF, body)
	if resp.StatusCode != http.StatusOK {
		b := decodeJSON(t, resp)
		t.Fatalf("status = %d, want 200; body = %v", resp.StatusCode, b)
	}
	result := decodeJSON(t, resp)
	if result["updated"] != true {
		t.Errorf("updated = %v, want true", result["updated"])
	}
}

func TestAPI_DisableAdmin_NotFound(t *testing.T) {
	resp := apiReq(t, "PUT", "/admins/nonexistent/disable", env.superCookie, env.superCSRF, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestAPI_SwapPool_MissingPath(t *testing.T) {
	resp := apiReq(t, "POST", "/pool/swap", env.superCookie, env.superCSRF, `{}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()
}
