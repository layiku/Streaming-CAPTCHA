//go:build e2e

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// TestE2E_CaptchaClient starts a real HTTP server that serves the WebRTC
// /offer endpoint plus the captcha bundle and fixture HTML, then delegates
// browser-side assertions to Playwright.
//
// Prerequisites (run once):
//
//	cd web/captcha && npm install && npx playwright install chromium && npm run build
//
// Run:
//
//	CGO_ENABLED=0 go test -tags e2e -timeout 120s -run TestE2E_CaptchaClient ./cmd/server/
func TestE2E_CaptchaClient(t *testing.T) {
	if _, err := exec.LookPath("npx"); err != nil {
		t.Skip("npx not in PATH — skipping E2E tests")
	}

	// Resolve paths relative to this file's directory (cmd/server/).
	_, thisFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")
	captchaDist := filepath.Join(repoRoot, "web", "captcha", "dist")
	fixtureDir := filepath.Join(repoRoot, "web", "captcha", "e2e")
	playwrightDir := filepath.Join(repoRoot, "web", "captcha")

	// Verify the captcha bundle has been built.
	if _, err := os.Stat(filepath.Join(captchaDist, "lsdc-captcha.mjs")); err != nil {
		t.Skip("web/captcha/dist/lsdc-captcha.mjs not found — run: cd web/captcha && npm run build")
	}

	srv, _, _ := buildServer(t)

	mux := http.NewServeMux()
	// WebRTC offer endpoint.
	mux.HandleFunc("/offer", srv.OfferHandler)
	// Captcha JS bundle served at /captcha/*.
	mux.Handle("/captcha/", http.StripPrefix("/captcha/", http.FileServer(http.Dir(captchaDist))))
	// Fixture HTML served at /.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(fixtureDir, "fixture.html"))
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()

	cmd := exec.Command("npx", "playwright", "test",
		"--project=chromium",
		"--reporter=line",
	)
	cmd.Dir = playwrightDir
	cmd.Env = append(os.Environ(), "E2E_BASE_URL="+ts.URL)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("playwright exited with error: %v", err)
	}
}
