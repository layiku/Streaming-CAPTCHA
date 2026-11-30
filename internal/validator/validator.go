// Package validator implements the 7-stage LSDC validation pipeline.
//
// Constraint: this package MUST NOT import internal/session.
// Session data required for validation is passed via ValidateRequest.
package validator

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/lsdc/lsdc/internal/config"
	"github.com/lsdc/lsdc/internal/metrics"
)

// ---------------------------------------------------------------------------
// Wire types (copied from docs/interfaces.md — do NOT import session)
// ---------------------------------------------------------------------------

// ValidateRequest carries all inputs to the 7-stage pipeline.
// Defined here so the validator never needs to import internal/session.
type ValidateRequest struct {
	SessionID         string
	PoolEpoch         uint64   // epoch captured when session was created
	Nonce             string
	ReportedFrame     uint32   // client-reported frame index
	ServerFrame       uint32   // latest frame index pushed by server
	ClickX            float32  // normalised [0, 1]
	ClickY            float32  // normalised [0, 1]
	TimingSamples     []int64  // client-side timestamps (ms)
	RTT               int64    // RTCP-measured round-trip time (ms)
	BehavioralSamples []BehavioralSample
}

// BehavioralSample is one mouse/pointer event from the client.
type BehavioralSample struct {
	T         int64   // milliseconds since challenge start
	X         float32 // normalised [0, 1]
	Y         float32 // normalised [0, 1]
	EventType string  // "move" | "click" | "scroll"
}

// ValidateResult is the output of the pipeline.
type ValidateResult struct {
	Pass        bool
	SignedToken string   // HMAC-SHA256 token; non-empty only on Pass
	FailStage   int      // 0 = pass; 1–7 = failing stage number
	FailReason  string   // machine-readable reason string
	Escalate    bool     // true when stage 6 triggers a secondary challenge
	FraudScore  float64  // BehavioralScorer output in [0, 1]; lower = more human
}

// ---------------------------------------------------------------------------
// Dependency interfaces (satisfied without importing internal/session or pool)
// ---------------------------------------------------------------------------

// NonceConsumer is satisfied by *session.Nonces.
type NonceConsumer interface {
	Consume(nonce string) error
}

// PoolReader provides per-frame metadata from the active pool.
// Implemented by an adapter in cmd/server that wraps pool.HotColdPool.
type PoolReader interface {
	// Epoch returns the current hot-pool epoch.
	Epoch() uint64
	// FrameInfo returns the metadata stored in the IndexRecord for frameIndex.
	FrameInfo(frameIndex uint32) (luminanceDelta float32, pulseAngle uint32, err error)
	// FrameCount returns the total number of frames in the active pool.
	FrameCount() uint32
}

// ---------------------------------------------------------------------------
// Frame geometry constants (kept in sync with internal/renderer)
// ---------------------------------------------------------------------------

const (
	frameDurationMs = 100   // milliseconds per frame at 10 FPS
	frameWidth      = 320.0 // renderer.Width
	frameHeight     = 240.0 // renderer.Height
	ringCX          = frameWidth / 2.0
	ringCY          = frameHeight / 2.0
	ringInnerPx     = 70.0 // renderer.ringInner
	ringOuterPx     = 100.0 // renderer.ringOuter
	// segHalfDeg is ±30° matching renderer.segHalfWidth.
	segHalfDeg = 30.0
	// pulseMinDeltaL is the minimum CIELAB DeltaL* required for a pulse frame
	// (pulse >= 30, decoy < 15).
	pulseMinDeltaL = 30.0
)

// ---------------------------------------------------------------------------
// Validator
// ---------------------------------------------------------------------------

// Validator runs the 7-stage validation pipeline.
type Validator interface {
	Validate(ctx context.Context, req ValidateRequest) ValidateResult
}

// pipeline is the concrete Validator implementation.
type pipeline struct {
	cfg      *config.Config
	pool     PoolReader
	nonces   NonceConsumer
	metrics  *metrics.MetricsCollector
	scorer   BehavioralScorer
}

// New returns a Validator.  m may be nil (metrics are skipped when nil).
func New(cfg *config.Config, pool PoolReader, nonces NonceConsumer, m *metrics.MetricsCollector) Validator {
	w := BehavioralWeights{
		Curvature: cfg.BehavioralWeightCurvature,
		Fitts:     cfg.BehavioralWeightFitts,
		Accel:     cfg.BehavioralWeightAccel,
		Pause:     cfg.BehavioralWeightPause,
	}
	return &pipeline{
		cfg:     cfg,
		pool:    pool,
		nonces:  nonces,
		metrics: m,
		scorer:  NewBehavioralScorer(w),
	}
}

// Validate runs all 7 stages and returns a ValidateResult.
func (p *pipeline) Validate(_ context.Context, req ValidateRequest) ValidateResult {
	// -----------------------------------------------------------------------
	// Stage 1 — Nonce consumption (single-use guarantee).
	// -----------------------------------------------------------------------
	if err := p.nonces.Consume(req.Nonce); err != nil {
		return p.fail(1, "nonce_invalid")
	}

	// -----------------------------------------------------------------------
	// Stage 2 — Pool epoch check.
	// -----------------------------------------------------------------------
	if req.PoolEpoch != p.pool.Epoch() {
		return p.fail(2, "epoch_mismatch")
	}

	// -----------------------------------------------------------------------
	// Stage 3 — Frame mapping with RTT compensation.
	// rttFrames is the number of frames the video has advanced in one-way
	// latency (RTT/2).  At 10 FPS each frame is 100 ms.
	// The client observes frames roughly rttFrames behind the server's
	// latest pushed frame (ServerFrame).
	// -----------------------------------------------------------------------
	rttFrames := int64(math.Round(float64(req.RTT) / 2.0 / frameDurationMs))
	expectedFrame := int64(req.ServerFrame) - rttFrames

	// -----------------------------------------------------------------------
	// Stage 4 — Tolerance window [±ToleranceFrames].
	// -----------------------------------------------------------------------
	tolerance := int64(p.cfg.ToleranceFrames)
	if tolerance <= 0 {
		tolerance = 2
	}
	delta := absDiffInt64(int64(req.ReportedFrame), expectedFrame)
	if delta > uint64(tolerance) {
		return p.fail(4, fmt.Sprintf("frame_delta_%d_exceeds_tolerance_%d", delta, tolerance))
	}

	// -----------------------------------------------------------------------
	// Stage 5 — Spatial & luminance check: verify the reported frame is an
	// active pulse frame (not a decoy) and the click falls inside the pulse
	// segment on the ring.
	// -----------------------------------------------------------------------
	frameCount := p.pool.FrameCount()
	if frameCount == 0 {
		return p.fail(5, "pool_empty")
	}
	idx := req.ReportedFrame % frameCount
	luminanceDelta, pulseAngle, err := p.pool.FrameInfo(idx)
	if err != nil {
		return p.fail(5, "frame_info_error")
	}
	if luminanceDelta < pulseMinDeltaL {
		return p.fail(5, "decoy_frame")
	}
	if !clickInPulseSegment(req.ClickX, req.ClickY, float64(pulseAngle)) {
		return p.fail(5, "spatial_mismatch")
	}

	// -----------------------------------------------------------------------
	// Stage 6 — Behavioral scorer.
	// -----------------------------------------------------------------------
	fraudScore := p.scorer.Score(req.BehavioralSamples)

	// -----------------------------------------------------------------------
	// Stage 7 — Decision.
	// -----------------------------------------------------------------------
	threshold := p.cfg.BehaviorThreshold
	if threshold <= 0 {
		threshold = 0.70
	}

	var result ValidateResult
	result.FraudScore = fraudScore

	switch {
	case fraudScore > 0.90:
		result.FailStage = 7
		result.FailReason = "behavioral_bot"
		p.record(metrics.ValidationFail, fraudScore)

	case fraudScore > threshold:
		result.Escalate = true
		result.FailStage = 0 // escalate is not a hard failure
		result.FailReason = "behavioral_escalate"
		p.record(metrics.ValidationEscalate, fraudScore)

	default:
		result.Pass = true
		result.SignedToken = p.signToken(req.SessionID)
		p.record(metrics.ValidationPass, fraudScore)
	}

	return result
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func (p *pipeline) fail(stage int, reason string) ValidateResult {
	p.record(metrics.ValidationFail, 1.0)
	return ValidateResult{FailStage: stage, FailReason: reason, FraudScore: 1.0}
}

func (p *pipeline) record(result metrics.ValidationResult, score float64) {
	if p.metrics != nil {
		p.metrics.RecordValidation(result, score)
	}
}

// signToken returns a compact HMAC-SHA256 token encoding sessionID + timestamp.
func (p *pipeline) signToken(sessionID string) string {
	ts := fmt.Sprintf("%d", time.Now().UnixMilli())
	payload := sessionID + ":" + ts
	mac := hmac.New(sha256.New, []byte(p.cfg.ConsoleSecret))
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

// clickInPulseSegment returns true when the normalised click position (cx, cy)
// in [0, 1]×[0, 1] maps to a pixel within the 320×240 ring (70–100 px radius)
// and within ±segHalfDeg of pulseAngleDeg [0, 360).
func clickInPulseSegment(cx, cy float32, pulseAngleDeg float64) bool {
	if cx < 0 || cx > 1 || cy < 0 || cy > 1 {
		return false
	}

	// Convert normalised coordinates back to pixel space so the 4:3 aspect
	// ratio does not distort either radius or angle.
	dx := float64(cx)*frameWidth - ringCX
	dy := float64(cy)*frameHeight - ringCY

	// Angle of click from ring centre [0°, 360°).
	theta := math.Atan2(dy, dx) * (180.0 / math.Pi)
	if theta < 0 {
		theta += 360.0
	}

	// Angular distance (handles 0°/360° wrap).
	diff := math.Abs(theta - pulseAngleDeg)
	if diff > 180.0 {
		diff = 360.0 - diff
	}

	r := math.Sqrt(dx*dx + dy*dy)
	return r >= ringInnerPx && r <= ringOuterPx && diff <= segHalfDeg
}

// absDiffInt64 returns |a - b| as uint64 without overflowing near MinInt64.
func absDiffInt64(a, b int64) uint64 {
	if a >= b {
		return uint64(a - b)
	}
	return uint64(b - a)
}

// withinTolerance is exported for testing.
func withinTolerance(reported, expected int64, tolerance int) bool {
	if tolerance < 0 {
		return false
	}
	return absDiffInt64(reported, expected) <= uint64(tolerance)
}

// ErrNonceInvalid is a sentinel used in tests.
var ErrNonceInvalid = errors.New("nonce invalid")
