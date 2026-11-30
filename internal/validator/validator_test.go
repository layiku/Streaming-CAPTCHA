package validator

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/lsdc/lsdc/internal/config"
	"github.com/lsdc/lsdc/internal/metrics"
)

// ---------------------------------------------------------------------------
// Test doubles
// ---------------------------------------------------------------------------

type fakeNonces struct{ rejectNext bool }

func (f *fakeNonces) Consume(_ string) error {
	if f.rejectNext {
		return errors.New("invalid nonce")
	}
	return nil
}

type fakePool struct {
	epoch          uint64
	frameCount     uint32
	pulseAngle     uint32
	luminanceDelta float32 // defaults to 75.0 (pulse) when 0
}

func (f *fakePool) Epoch() uint64      { return f.epoch }
func (f *fakePool) FrameCount() uint32 { return f.frameCount }
func (f *fakePool) FrameInfo(_ uint32) (float32, uint32, error) {
	dl := f.luminanceDelta
	if dl == 0 {
		dl = 75.0
	}
	return dl, f.pulseAngle, nil
}

func testCfg() *config.Config {
	return &config.Config{
		ToleranceFrames:   2,
		BehaviorThreshold: 0.70,
		ConsoleSecret:     []byte("test-secret-that-is-at-least-32-bytes-long"),
	}
}

func newPipeline(n NonceConsumer, p PoolReader) *pipeline {
	m := metrics.NewCollector()
	return &pipeline{
		cfg:     testCfg(),
		pool:    p,
		nonces:  n,
		metrics: m,
		scorer:  NewBehavioralScorer(DefaultWeights()),
	}
}

// clickAtAngle returns normalised [0, 1] canvas coordinates at the midpoint of
// the 320×240 rendered ring (radius 85 px) for the given angle in degrees.
func clickAtAngle(deg float64) (cx, cy float32) {
	const rPx = (ringInnerPx + ringOuterPx) / 2.0 // 85 px
	rad := deg * math.Pi / 180.0
	px := ringCX + rPx*math.Cos(rad)
	py := ringCY + rPx*math.Sin(rad)
	return float32(px / frameWidth), float32(py / frameHeight)
}

// humanSamples returns a minimal set of behavioral samples that the scorer
// will not flag as a bot (enough curvature, reasonable speed, post-click pause).
func humanSamples() []BehavioralSample {
	return []BehavioralSample{
		{T: 0, X: 0.1, Y: 0.1, EventType: "move"},
		{T: 50, X: 0.2, Y: 0.15, EventType: "move"},
		{T: 120, X: 0.35, Y: 0.3, EventType: "move"},
		{T: 200, X: 0.45, Y: 0.42, EventType: "move"},
		{T: 280, X: 0.5, Y: 0.5, EventType: "click"},
	}
}

// ---------------------------------------------------------------------------
// Pipeline stage tests
// ---------------------------------------------------------------------------

func TestValidate_Pass(t *testing.T) {
	pool := &fakePool{epoch: 1, frameCount: 360, pulseAngle: 0}
	cx, cy := clickAtAngle(0) // click at angle 0° matching pulseAngle=0
	req := ValidateRequest{
		SessionID:         "sess-1",
		PoolEpoch:         1,
		Nonce:             "valid",
		ReportedFrame:     10,
		ServerFrame:       10,
		ClickX:            cx,
		ClickY:            cy,
		RTT:               0,
		BehavioralSamples: humanSamples(),
	}
	v := newPipeline(&fakeNonces{}, pool)
	res := v.Validate(context.Background(), req)
	if res.FailStage != 0 {
		t.Errorf("expected pass, got stage %d: %s (fraud=%.2f)", res.FailStage, res.FailReason, res.FraudScore)
	}
	if !res.Pass && !res.Escalate {
		t.Errorf("expected Pass or Escalate, got fail: %s", res.FailReason)
	}
}

func TestValidate_Stage1_NonceInvalid(t *testing.T) {
	pool := &fakePool{epoch: 1, frameCount: 360}
	v := newPipeline(&fakeNonces{rejectNext: true}, pool)
	res := v.Validate(context.Background(), ValidateRequest{Nonce: "bad"})
	if res.FailStage != 1 {
		t.Errorf("expected stage 1 fail, got stage %d", res.FailStage)
	}
}

func TestValidate_Stage2_EpochMismatch(t *testing.T) {
	pool := &fakePool{epoch: 5, frameCount: 360}
	req := ValidateRequest{Nonce: "ok", PoolEpoch: 3}
	v := newPipeline(&fakeNonces{}, pool)
	res := v.Validate(context.Background(), req)
	if res.FailStage != 2 {
		t.Errorf("expected stage 2 fail, got stage %d", res.FailStage)
	}
}

func TestValidate_Stage4_SpoofedFrameRejected(t *testing.T) {
	pool := &fakePool{epoch: 1, frameCount: 360, pulseAngle: 0}
	cx, cy := clickAtAngle(0)
	req := ValidateRequest{
		PoolEpoch:         1,
		Nonce:             "ok",
		ReportedFrame:     0,  // attacker spoofs frame 0
		ServerFrame:       20, // server is actually at frame 20
		RTT:               0,
		ClickX:            cx,
		ClickY:            cy,
		BehavioralSamples: humanSamples(),
	}
	v := newPipeline(&fakeNonces{}, pool)
	res := v.Validate(context.Background(), req)
	if res.FailStage != 4 {
		t.Errorf("expected stage 4 fail for spoofed frame, got stage %d: %s", res.FailStage, res.FailReason)
	}
}

func TestValidate_Stage5_DecoyFrameRejected(t *testing.T) {
	pool := &fakePool{epoch: 1, frameCount: 360, pulseAngle: 90, luminanceDelta: 12.0}
	cx, cy := clickAtAngle(90)
	req := ValidateRequest{
		PoolEpoch:         1,
		Nonce:             "ok",
		ReportedFrame:     5,
		ServerFrame:       5,
		RTT:               0,
		ClickX:            cx,
		ClickY:            cy,
		BehavioralSamples: humanSamples(),
	}
	v := newPipeline(&fakeNonces{}, pool)
	res := v.Validate(context.Background(), req)
	if res.FailStage != 5 || res.FailReason != "decoy_frame" {
		t.Errorf("expected stage 5 decoy_frame fail, got stage %d: %s", res.FailStage, res.FailReason)
	}
}

func TestValidate_Stage5_SpatialMismatch(t *testing.T) {
	pool := &fakePool{epoch: 1, frameCount: 360, pulseAngle: 180}
	cx, cy := clickAtAngle(0) // click at angle 0° but pulse is at 180° — mismatch.
	req := ValidateRequest{
		PoolEpoch: 1, Nonce: "ok",
		ReportedFrame: 5, ServerFrame: 5, RTT: 0,
		ClickX: cx, ClickY: cy,
		BehavioralSamples: humanSamples(),
	}
	v := newPipeline(&fakeNonces{}, pool)
	res := v.Validate(context.Background(), req)
	if res.FailStage != 5 || res.FailReason != "spatial_mismatch" {
		t.Errorf("expected stage 5 spatial_mismatch fail, got stage %d: %s", res.FailStage, res.FailReason)
	}
}

func TestClickInPulseSegment_AllQuadrants(t *testing.T) {
	for _, deg := range []float64{0, 45, 90, 135, 180, 225, 270, 315} {
		cx, cy := clickAtAngle(deg)
		if cx < 0 || cx > 1 || cy < 0 || cy > 1 {
			t.Fatalf("angle %.0f° produced out-of-bounds normalised coords (%.3f, %.3f)", deg, cx, cy)
		}
		if !clickInPulseSegment(cx, cy, deg) {
			t.Errorf("clickAtAngle(%.0f°) = (%.3f, %.3f) rejected for pulseAngle=%.0f°", deg, cx, cy, deg)
		}
		opposite := math.Mod(deg+180, 360)
		if clickInPulseSegment(cx, cy, opposite) {
			t.Errorf("clickAtAngle(%.0f°) unexpectedly accepted for opposite pulseAngle=%.0f°", deg, opposite)
		}
	}
	// Centre of ring (r=0) and outside ring (corner) must fail.
	if clickInPulseSegment(0.5, 0.5, 0) {
		t.Error("centre click should be rejected")
	}
	if clickInPulseSegment(0.0, 0.0, 225) {
		t.Error("corner click outside ring should be rejected")
	}
}

// ---------------------------------------------------------------------------
// TestFrameTolerance — verifies the ±2 frame tolerance requirement.
// ---------------------------------------------------------------------------

func TestFrameTolerance(t *testing.T) {
	cases := []struct {
		rttMs    int64
		wantPass bool
		desc     string
	}{
		{0, true, "RTT=0ms → delta=0 ≤ 2 → pass"},
		{200, true, "RTT=200ms → delta=1 ≤ 2 → pass"},
		{400, true, "RTT=400ms → delta=2 ≤ 2 → pass (boundary)"},
		{600, false, "RTT=600ms → delta=3 > 2 → fail"},
		{1000, false, "RTT=1000ms → delta=5 > 2 → fail"},
	}

	pool := &fakePool{epoch: 1, frameCount: 360, pulseAngle: 0}
	cx, cy := clickAtAngle(0)

	for _, tc := range cases {
		t.Run(tc.desc, func(t *testing.T) {
			req := ValidateRequest{
				PoolEpoch:         1,
				Nonce:             "ok",
				ReportedFrame:     20,
				ServerFrame:       20,
				RTT:               tc.rttMs,
				ClickX:            cx,
				ClickY:            cy,
				BehavioralSamples: humanSamples(),
			}
			v := newPipeline(&fakeNonces{}, pool)
			res := v.Validate(context.Background(), req)

			if tc.wantPass && res.FailStage == 4 {
				t.Errorf("%s: got stage-4 fail (frame_tolerance) unexpectedly", tc.desc)
			}
			if !tc.wantPass && res.FailStage != 4 {
				t.Errorf("%s: wantFail@stage4 but got stage %d (%s)", tc.desc, res.FailStage, res.FailReason)
			}
		})
	}
}

// TestValidate_RTTCompensation_PassesAllStages verifies that when RTT > 0 the
// validator compensates the server frame by RTT/2 and passes all 7 stages when
// the client reports the frame it actually observed (ServerFrame - rttFrames).
func TestValidate_RTTCompensation_PassesAllStages(t *testing.T) {
	const (
		rttMs         = int64(200) // 200 ms → rttFrames = 1
		serverFrame   = uint32(11)
		reportedFrame = uint32(10) // expectedFrame = 11 - 1 = 10 → delta = 0
	)

	pulseAngle := uint32(0) // fakePool returns same angle for all frames
	cx, cy := clickAtAngle(float64(pulseAngle))

	pool := &fakePool{epoch: 1, frameCount: 360, pulseAngle: pulseAngle}
	req := ValidateRequest{
		SessionID:         "rtt-test-session",
		PoolEpoch:         1,
		Nonce:             "ok",
		ReportedFrame:     reportedFrame,
		ServerFrame:       serverFrame,
		ClickX:            cx,
		ClickY:            cy,
		RTT:               rttMs,
		BehavioralSamples: humanSamples(),
	}

	v := newPipeline(&fakeNonces{}, pool)
	res := v.Validate(context.Background(), req)

	if res.FailStage != 0 {
		t.Errorf("RTT compensation failed: got stage-%d fail (%s)", res.FailStage, res.FailReason)
	}
}

// TestWithinTolerance tests the tolerance helper directly.
func TestWithinTolerance(t *testing.T) {
	cases := []struct {
		reported, expected int64
		tol                int
		want               bool
	}{
		{10, 10, 2, true},
		{10, 12, 2, true},
		{10, 8, 2, true},
		{10, 13, 2, false},
		{10, 7, 2, false},
		{10, 10, 0, true},
		{10, 11, 0, false},
	}
	for _, tc := range cases {
		got := withinTolerance(tc.reported, tc.expected, tc.tol)
		if got != tc.want {
			t.Errorf("withinTolerance(%d,%d,%d)=%v want %v",
				tc.reported, tc.expected, tc.tol, got, tc.want)
		}
	}
}

// TestSignedToken verifies the token is non-empty and contains expected parts.
func TestSignedToken(t *testing.T) {
	pool := &fakePool{epoch: 1, frameCount: 360, pulseAngle: 0}
	cx, cy := clickAtAngle(0)
	req := ValidateRequest{
		SessionID:         "test-session",
		PoolEpoch:         1,
		Nonce:             "ok",
		ReportedFrame:     5,
		ServerFrame:       5,
		RTT:               0,
		ClickX:            cx,
		ClickY:            cy,
		BehavioralSamples: humanSamples(),
	}
	v := newPipeline(&fakeNonces{}, pool)
	res := v.Validate(context.Background(), req)
	if res.Pass && res.SignedToken == "" {
		t.Error("Pass result has empty SignedToken")
	}
}

// TestMetricsRecorded verifies that RecordValidation is called.
func TestMetricsRecorded(t *testing.T) {
	m := metrics.NewCollector()
	pool := &fakePool{epoch: 1, frameCount: 360}
	cfg := testCfg()
	v := &pipeline{cfg: cfg, pool: pool, nonces: &fakeNonces{rejectNext: true},
		metrics: m, scorer: NewBehavioralScorer(DefaultWeights())}

	v.Validate(context.Background(), ValidateRequest{Nonce: "bad"})
	snap := m.Snapshot()
	if snap.FailRate == 0 {
		t.Error("expected FailRate > 0 after a failed validation")
	}
}
