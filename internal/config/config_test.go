package config

import (
	"errors"
	"os"
	"testing"
	"time"
)

// secret32 is a 32-byte test secret.
const secret32 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" // exactly 32 bytes

func TestLoad_MissingSecret(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", "")
	_, err := Load()
	if !errors.Is(err, ErrMissingConsoleSecret) {
		t.Fatalf("expected ErrMissingConsoleSecret, got %v", err)
	}
}

func TestLoad_ShortSecret(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", "tooshort") // 8 bytes
	_, err := Load()
	if !errors.Is(err, ErrMissingConsoleSecret) {
		t.Fatalf("expected ErrMissingConsoleSecret for short secret, got %v", err)
	}
}

func TestLoad_ExactlyMinSecret(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(cfg.ConsoleSecret) != secret32 {
		t.Fatalf("secret mismatch")
	}
}

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	// Clear other vars that might be set in the environment.
	for _, k := range []string{"LSDC_ADDR", "LSDC_POOL_PATH", "LSDC_DEV", "LSDC_CONFIG"} {
		t.Setenv(k, "")
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Addr != "0.0.0.0:8099" {
		t.Errorf("default addr: want 0.0.0.0:8099, got %s", cfg.Addr)
	}
	if cfg.MaxSessions != 10000 {
		t.Errorf("default MaxSessions: want 10000, got %d", cfg.MaxSessions)
	}
	if cfg.SessionTTL != 30*time.Second {
		t.Errorf("default SessionTTL: want 30s, got %v", cfg.SessionTTL)
	}
	if cfg.AdminBcryptCost != 12 {
		t.Errorf("default AdminBcryptCost: want 12, got %d", cfg.AdminBcryptCost)
	}
	if cfg.ToleranceFrames != 2 {
		t.Errorf("default ToleranceFrames: want 2, got %d", cfg.ToleranceFrames)
	}
}

func TestLoad_AddrEnvOverride(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	t.Setenv("LSDC_ADDR", ":9191")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Addr != ":9191" {
		t.Errorf("addr override: want :9191, got %s", cfg.Addr)
	}
}

func TestLoad_DevMode(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	t.Setenv("LSDC_DEV", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.Dev {
		t.Error("expected Dev=true")
	}
}

func TestLoad_YAMLFile(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)

	// Write a temp YAML file.
	f, err := os.CreateTemp(t.TempDir(), "lsdc-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("max_sessions: 500\nnoise_octaves: 6\nsession_ttl: 45s\n")
	f.Close()

	t.Setenv("LSDC_CONFIG", f.Name())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxSessions != 500 {
		t.Errorf("yaml MaxSessions: want 500, got %d", cfg.MaxSessions)
	}
	if cfg.NoiseOctaves != 6 {
		t.Errorf("yaml NoiseOctaves: want 6, got %d", cfg.NoiseOctaves)
	}
	if cfg.SessionTTL != 45*time.Second {
		t.Errorf("yaml SessionTTL: want 45s, got %v", cfg.SessionTTL)
	}
}

func TestLoad_YAMLFile_MissingOK(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	// No LSDC_CONFIG set — should succeed with defaults.
	t.Setenv("LSDC_CONFIG", "")

	_, err := Load()
	if err != nil {
		t.Fatalf("unexpected error without yaml file: %v", err)
	}
}

func TestSnapshot_RedactsSensitiveFields(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	t.Setenv("LSDC_ADMIN_SEED_PASS", "supersecret")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	snap := cfg.Snapshot()
	if snap.ConsoleSecret != nil {
		t.Error("Snapshot should nil ConsoleSecret")
	}
	if snap.AdminSeedPass != "" {
		t.Error("Snapshot should clear AdminSeedPass")
	}
}

func TestHotReload(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	err = cfg.HotReload(map[string]any{
		"noise_octaves":      6,
		"behavior_threshold": 0.85,
		"rate_limit_per_min": 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NoiseOctaves != 6 {
		t.Errorf("HotReload NoiseOctaves: want 6, got %d", cfg.NoiseOctaves)
	}
	if cfg.BehaviorThreshold != 0.85 {
		t.Errorf("HotReload BehaviorThreshold: want 0.85, got %f", cfg.BehaviorThreshold)
	}
	if cfg.RateLimitPerMin != 20 {
		t.Errorf("HotReload RateLimitPerMin: want 20, got %d", cfg.RateLimitPerMin)
	}
}

// ---------------------------------------------------------------------------
// Issue 1: DataPath separation
// ---------------------------------------------------------------------------

func TestLoad_DataPath_DefaultsToPoolPath(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	t.Setenv("LSDC_POOL_PATH", "/tmp/pool")
	t.Setenv("LSDC_DATA_PATH", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DataPath != "/tmp/pool" {
		t.Errorf("DataPath should default to PoolPath, got %q", cfg.DataPath)
	}
}

func TestLoad_DataPath_EnvOverride(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	t.Setenv("LSDC_POOL_PATH", "/tmp/pool")
	t.Setenv("LSDC_DATA_PATH", "/tmp/data")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DataPath != "/tmp/data" {
		t.Errorf("DataPath env override: want /tmp/data, got %q", cfg.DataPath)
	}
	if cfg.PoolPath != "/tmp/pool" {
		t.Errorf("PoolPath should be unchanged: want /tmp/pool, got %q", cfg.PoolPath)
	}
}

func TestLoad_DataPath_YAMLOverride(t *testing.T) {
	// DataPath is not a YAML field — verify env override still works alongside YAML.
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	t.Setenv("LSDC_POOL_PATH", "/tmp/pool")
	t.Setenv("LSDC_DATA_PATH", "/tmp/yamldata")

	f, err := os.CreateTemp(t.TempDir(), "lsdc-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("max_sessions: 200\n")
	f.Close()
	t.Setenv("LSDC_CONFIG", f.Name())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DataPath != "/tmp/yamldata" {
		t.Errorf("DataPath with YAML: want /tmp/yamldata, got %q", cfg.DataPath)
	}
	if cfg.MaxSessions != 200 {
		t.Errorf("YAML MaxSessions: want 200, got %d", cfg.MaxSessions)
	}
}

// ---------------------------------------------------------------------------
// Issue 3: DCMsgRateLimit
// ---------------------------------------------------------------------------

func TestLoad_DCMsgRateLimit_Default(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DCMsgRateLimit != 10 {
		t.Errorf("default DCMsgRateLimit: want 10, got %d", cfg.DCMsgRateLimit)
	}
}

func TestHotReload_DCMsgRateLimit(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	if err := cfg.HotReload(map[string]any{"dc_msg_rate_limit": 25}); err != nil {
		t.Fatal(err)
	}
	if cfg.DCMsgRateLimit != 25 {
		t.Errorf("HotReload DCMsgRateLimit: want 25, got %d", cfg.DCMsgRateLimit)
	}
}

func TestHotReload_DCMsgRateLimit_InvalidIgnored(t *testing.T) {
	t.Setenv("LSDC_CONSOLE_SECRET", secret32)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	original := cfg.DCMsgRateLimit

	// Zero and negative values must be ignored.
	if err := cfg.HotReload(map[string]any{"dc_msg_rate_limit": 0}); err != nil {
		t.Fatal(err)
	}
	if cfg.DCMsgRateLimit != original {
		t.Errorf("DCMsgRateLimit should not change for value 0, got %d", cfg.DCMsgRateLimit)
	}

	if err := cfg.HotReload(map[string]any{"dc_msg_rate_limit": -5}); err != nil {
		t.Fatal(err)
	}
	if cfg.DCMsgRateLimit != original {
		t.Errorf("DCMsgRateLimit should not change for negative value, got %d", cfg.DCMsgRateLimit)
	}
}
