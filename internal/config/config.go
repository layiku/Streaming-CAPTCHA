package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"
)

// ErrMissingConsoleSecret is returned when LSDC_CONSOLE_SECRET is absent or
// shorter than 32 bytes.
var ErrMissingConsoleSecret = errors.New(
	"config: LSDC_CONSOLE_SECRET is unset or shorter than 32 bytes",
)

// Config holds all runtime configuration for the LSDC server.
type Config struct {
	// Network
	Addr string // LSDC_ADDR, default "0.0.0.0:8099"

	// Storage
	PoolPath   string // LSDC_POOL_PATH
	DataPath   string // LSDC_DATA_PATH; defaults to PoolPath when unset
	ConfigFile string // LSDC_CONFIG

	// Mode
	Dev bool // LSDC_DEV

	// Auth (sensitive)
	ConsoleSecret   []byte // LSDC_CONSOLE_SECRET, min 32 bytes, required
	AdminBcryptCost int    // LSDC_ADMIN_BCRYPT_COST, default 12

	// Seed account (first-run only)
	AdminSeedUser string // LSDC_ADMIN_SEED_USER
	AdminSeedPass string // LSDC_ADMIN_SEED_PASS

	// Behavioral scorer signal weights (YAML / hot-reloadable)
	BehavioralWeightCurvature float64 // behavioral_weight_curvature, default 0.25
	BehavioralWeightFitts     float64 // behavioral_weight_fitts,     default 0.35
	BehavioralWeightAccel     float64 // behavioral_weight_accel,     default 0.25
	BehavioralWeightPause     float64 // behavioral_weight_pause,     default 0.15

	// Tuning (YAML / hot-reloadable)
	MaxSessions       int           // max_sessions, default 10000
	SessionTTL        time.Duration // session_ttl, default 30s
	ICETimeoutSec     int           // ice_timeout_sec, default 5
	DCOpenTimeoutSec  int           // dc_open_timeout_sec, default 3
	ForceDrainSec     int           // force_drain_sec, default 35
	PoolSwapIntervalM int           // pool_swap_interval_min, default 10
	NoiseOctaves      int           // noise_octaves, default 4
	NoisePersistence  float64       // noise_persistence, default 0.5
	ToleranceFrames   int           // tolerance_frames, default 2
	BehaviorThreshold float64       // behavior_threshold, default 0.70
	RateLimitPerMin   int           // rate_limit_per_min, default 10
	DCMsgRateLimit    int           // dc_msg_rate_limit, default 10
}

// yamlFile is the subset of Config that can be set via lsdc.yaml.
type yamlFile struct {
	BehavioralWeightCurvature float64 `yaml:"behavioral_weight_curvature"`
	BehavioralWeightFitts     float64 `yaml:"behavioral_weight_fitts"`
	BehavioralWeightAccel     float64 `yaml:"behavioral_weight_accel"`
	BehavioralWeightPause     float64 `yaml:"behavioral_weight_pause"`
	MaxSessions               int     `yaml:"max_sessions"`
	SessionTTL        string  `yaml:"session_ttl"`
	ICETimeoutSec     int     `yaml:"ice_timeout_sec"`
	DCOpenTimeoutSec  int     `yaml:"dc_open_timeout_sec"`
	ForceDrainSec     int     `yaml:"force_drain_sec"`
	PoolSwapIntervalM int     `yaml:"pool_swap_interval_min"`
	NoiseOctaves      int     `yaml:"noise_octaves"`
	NoisePersistence  float64 `yaml:"noise_persistence"`
	ToleranceFrames   int     `yaml:"tolerance_frames"`
	BehaviorThreshold float64 `yaml:"behavior_threshold"`
	RateLimitPerMin   int     `yaml:"rate_limit_per_min"`
	DCMsgRateLimit    int     `yaml:"dc_msg_rate_limit"`
}

// Load reads configuration from environment variables and an optional YAML
// file. Returns ErrMissingConsoleSecret if LSDC_CONSOLE_SECRET is absent or
// shorter than 32 bytes.
func Load() (*Config, error) {
	c := defaults()

	// YAML file is lowest priority — apply before env overrides.
	if path := getenv("LSDC_CONFIG"); path != "" {
		c.ConfigFile = path
		if err := c.applyYAML(path); err != nil {
			return nil, fmt.Errorf("config: load yaml %q: %w", path, err)
		}
	}

	// Environment variables override YAML values.
	c.applyEnv()

	// DataPath defaults to PoolPath when not explicitly set.
	if c.DataPath == "" {
		c.DataPath = c.PoolPath
	}

	if len(c.ConsoleSecret) < 32 {
		return nil, ErrMissingConsoleSecret
	}

	return c, nil
}

// HotReload merges updatable fields from a partial map (used by the console
// API to apply live config changes). Non-updatable fields are ignored.
func (c *Config) HotReload(fields map[string]any) error {
	for k, v := range fields {
		switch k {
		case "max_sessions":
			if n, ok := toInt(v); ok && n > 0 {
				c.MaxSessions = n
			}
		case "session_ttl":
			if s, ok := v.(string); ok {
				if d, err := time.ParseDuration(s); err == nil {
					c.SessionTTL = d
				}
			}
		case "noise_octaves":
			if n, ok := toInt(v); ok && n >= 1 && n <= 8 {
				c.NoiseOctaves = n
			}
		case "noise_persistence":
			if f, ok := toFloat(v); ok && f > 0 {
				c.NoisePersistence = f
			}
		case "tolerance_frames":
			if n, ok := toInt(v); ok && n >= 1 && n <= 5 {
				c.ToleranceFrames = n
			}
		case "behavior_threshold":
			if f, ok := toFloat(v); ok && f >= 0.5 && f <= 0.99 {
				c.BehaviorThreshold = f
			}
		case "rate_limit_per_min":
			if n, ok := toInt(v); ok && n > 0 {
				c.RateLimitPerMin = n
			}
		case "dc_msg_rate_limit":
			if n, ok := toInt(v); ok && n > 0 {
				c.DCMsgRateLimit = n
			}
		}
	}
	return nil
}

// Snapshot returns a copy of the config safe for JSON serialisation.
// Sensitive fields (ConsoleSecret, AdminSeedPass) are zeroed.
func (c *Config) Snapshot() Config {
	cp := *c
	cp.ConsoleSecret = nil
	cp.AdminSeedPass = ""
	return cp
}

// --- internal helpers --------------------------------------------------------

func defaults() *Config {
	return &Config{
		Addr:              "0.0.0.0:8099",
		AdminBcryptCost:   12,
		BehavioralWeightCurvature: 0.25,
		BehavioralWeightFitts:     0.35,
		BehavioralWeightAccel:     0.25,
		BehavioralWeightPause:     0.15,
		MaxSessions:       10000,
		SessionTTL:        30 * time.Second,
		ICETimeoutSec:     5,
		DCOpenTimeoutSec:  3,
		ForceDrainSec:     35,
		PoolSwapIntervalM: 10,
		NoiseOctaves:      4,
		NoisePersistence:  0.5,
		ToleranceFrames:   2,
		BehaviorThreshold: 0.70,
		RateLimitPerMin:   10,
		DCMsgRateLimit:    10,
	}
}

func (c *Config) applyEnv() {
	if v := getenv("LSDC_ADDR"); v != "" {
		c.Addr = v
	}
	if v := getenv("LSDC_POOL_PATH"); v != "" {
		c.PoolPath = v
	}
	if v := getenv("LSDC_DATA_PATH"); v != "" {
		c.DataPath = v
	}
	if v := getenv("LSDC_DEV"); v == "true" || v == "1" {
		c.Dev = true
	}
	if v := getenv("LSDC_CONSOLE_SECRET"); v != "" {
		c.ConsoleSecret = []byte(v)
	}
	if v := getenv("LSDC_ADMIN_BCRYPT_COST"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 12 {
			c.AdminBcryptCost = n
		}
	}
	if v := getenv("LSDC_ADMIN_SEED_USER"); v != "" {
		c.AdminSeedUser = v
	}
	if v := getenv("LSDC_ADMIN_SEED_PASS"); v != "" {
		c.AdminSeedPass = v
	}
}

func (c *Config) applyYAML(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	var y yamlFile
	if err := yaml.NewDecoder(f).Decode(&y); err != nil {
		return err
	}

	if y.BehavioralWeightCurvature > 0 {
		c.BehavioralWeightCurvature = y.BehavioralWeightCurvature
	}
	if y.BehavioralWeightFitts > 0 {
		c.BehavioralWeightFitts = y.BehavioralWeightFitts
	}
	if y.BehavioralWeightAccel > 0 {
		c.BehavioralWeightAccel = y.BehavioralWeightAccel
	}
	if y.BehavioralWeightPause > 0 {
		c.BehavioralWeightPause = y.BehavioralWeightPause
	}
	if y.MaxSessions > 0 {
		c.MaxSessions = y.MaxSessions
	}
	if y.SessionTTL != "" {
		if d, err := time.ParseDuration(y.SessionTTL); err == nil {
			c.SessionTTL = d
		}
	}
	if y.ICETimeoutSec > 0 {
		c.ICETimeoutSec = y.ICETimeoutSec
	}
	if y.DCOpenTimeoutSec > 0 {
		c.DCOpenTimeoutSec = y.DCOpenTimeoutSec
	}
	if y.ForceDrainSec > 0 {
		c.ForceDrainSec = y.ForceDrainSec
	}
	if y.PoolSwapIntervalM > 0 {
		c.PoolSwapIntervalM = y.PoolSwapIntervalM
	}
	if y.NoiseOctaves > 0 {
		c.NoiseOctaves = y.NoiseOctaves
	}
	if y.NoisePersistence > 0 {
		c.NoisePersistence = y.NoisePersistence
	}
	if y.ToleranceFrames > 0 {
		c.ToleranceFrames = y.ToleranceFrames
	}
	if y.BehaviorThreshold > 0 {
		c.BehaviorThreshold = y.BehaviorThreshold
	}
	if y.RateLimitPerMin > 0 {
		c.RateLimitPerMin = y.RateLimitPerMin
	}
	if y.DCMsgRateLimit > 0 {
		c.DCMsgRateLimit = y.DCMsgRateLimit
	}

	return nil
}

func getenv(key string) string { return os.Getenv(key) }

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case float64:
		return int(x), true
	case string:
		n, err := strconv.Atoi(x)
		return n, err == nil
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}
