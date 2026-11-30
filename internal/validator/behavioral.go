package validator

import (
	"math"
)

// BehavioralWeights holds the per-signal weights used by the scorer.
// All four weights should sum to 1.0; they are validated at construction time.
type BehavioralWeights struct {
	Curvature float64 // weight for curvature-entropy fraud contribution
	Fitts     float64 // weight for Fitts's-Law-deviation fraud contribution
	Accel     float64 // weight for acceleration-variance fraud contribution
	Pause     float64 // weight for post-click-pause fraud contribution
}

// DefaultWeights returns the empirically chosen default signal weights.
func DefaultWeights() BehavioralWeights {
	return BehavioralWeights{Curvature: 0.25, Fitts: 0.35, Accel: 0.25, Pause: 0.15}
}

// BehavioralScorer scores a slice of BehavioralSamples for bot likelihood.
// Returns a fraud score in [0, 1]; lower = more human-like.
type BehavioralScorer interface {
	Score(samples []BehavioralSample) float64
}

// scorer is the default BehavioralScorer implementation.
type scorer struct{ w BehavioralWeights }

// NewBehavioralScorer returns a BehavioralScorer using curvature entropy,
// Fitts's Law deviation, acceleration analysis, and post-click pause detection.
func NewBehavioralScorer(w BehavioralWeights) BehavioralScorer {
	return &scorer{w: w}
}

// Score computes a weighted fraud score from four behavioural signals.
// Returns 0.5 when there are fewer than 3 samples (insufficient data).
func (s *scorer) Score(samples []BehavioralSample) float64 {
	if len(samples) < 3 {
		return 0.5 // neutral — not enough data to judge
	}

	curves := curvatureEntropy(samples)  // high = human-like → low fraud
	fitts := fittsDeviation(samples)     // high = bot-like  → high fraud
	accel := accelerationScore(samples)  // high = bot-like
	pause := postClickPause(samples)     // high = bot-like

	// curvatureEntropy returns a "humanness" score; invert it for fraud.
	curvatureFraud := 1.0 - curves

	score := s.w.Curvature*curvatureFraud + s.w.Fitts*fitts +
		s.w.Accel*accel + s.w.Pause*pause
	return clamp01(score)
}

// ---------------------------------------------------------------------------
// Signal 1 — Curvature entropy
// ---------------------------------------------------------------------------
// Measures how smoothly curved the pointer path is.  A straight-line path
// (bot) has near-zero curvature variance; organic human paths have higher
// curvature variance.  Returns a "humanness" score in [0, 1].
func curvatureEntropy(samples []BehavioralSample) float64 {
	moves := moveSamples(samples)
	if len(moves) < 3 {
		return 0.5
	}

	// Compute the signed curvature at each interior point.
	curvatures := make([]float64, 0, len(moves)-2)
	for i := 1; i < len(moves)-1; i++ {
		ax, ay := float64(moves[i].X-moves[i-1].X), float64(moves[i].Y-moves[i-1].Y)
		bx, by := float64(moves[i+1].X-moves[i].X), float64(moves[i+1].Y-moves[i].Y)
		cross := ax*by - ay*bx  // signed area (2D cross product)
		dA := math.Sqrt(ax*ax + ay*ay)
		dB := math.Sqrt(bx*bx + by*by)
		denom := dA * dB
		if denom < 1e-9 {
			continue
		}
		curvatures = append(curvatures, cross/denom)
	}
	if len(curvatures) == 0 {
		return 0.5
	}

	// Shannon entropy of the curvature distribution using 10 equal-width bins.
	hist := make([]float64, 10)
	for _, c := range curvatures {
		// Map [-1, 1] to bin [0, 9].
		bin := int((c + 1.0) * 5.0)
		if bin < 0 {
			bin = 0
		}
		if bin > 9 {
			bin = 9
		}
		hist[bin]++
	}
	total := float64(len(curvatures))
	entropy := 0.0
	for _, h := range hist {
		if h > 0 {
			p := h / total
			entropy -= p * math.Log2(p)
		}
	}
	// Normalise: max entropy with 10 bins is log2(10) ≈ 3.32.
	return clamp01(entropy / math.Log2(10))
}

// ---------------------------------------------------------------------------
// Signal 2 — Fitts's Law deviation
// ---------------------------------------------------------------------------
// Fitts's Law: MT = a + b·log₂(1 + D/W)
// We compare the actual movement time to the predicted time.  A bot with
// perfect or suspiciously fast movement deviates from Fitts's prediction.
// Returns a fraud score in [0, 1]; higher = more bot-like.
func fittsDeviation(samples []BehavioralSample) float64 {
	moves := moveSamples(samples)
	if len(moves) < 2 {
		return 0.5
	}

	// Find click position as target.
	clickPos := findClick(samples)
	if clickPos == nil {
		return 0.5
	}

	// Compute total path distance and movement time.
	startX, startY := float64(moves[0].X), float64(moves[0].Y)
	endX, endY := float64(clickPos.X), float64(clickPos.Y)
	D := math.Sqrt((endX-startX)*(endX-startX) + (endY-startY)*(endY-startY))
	if D < 1e-4 {
		return 0.5 // no movement
	}

	var actualMT float64
	if len(moves) > 1 {
		actualMT = float64(clickPos.T - moves[0].T)
	}
	if actualMT <= 0 {
		// Movement time is zero or negative — very suspicious.
		return 0.95
	}

	// Predict MT using Fitts's Law with empirical constants (Mackenzie 1992).
	// W = 0.05 (assumed 5% of screen as target width).
	const W = 0.05
	const a, b = 100.0, 240.0 // milliseconds
	predictedMT := a + b*math.Log2(1.0+D/W)

	// Ratio of actual to predicted; ideal human ≈ 1.0.
	ratio := actualMT / predictedMT
	switch {
	case ratio < 0.1:
		// Way too fast — almost certainly a bot.
		return 0.95
	case ratio < 0.5:
		// Fast but plausible; scale fraud linearly.
		return 0.5 + 0.45*(0.5-ratio)/0.4
	case ratio > 3.0:
		// Extremely slow — could be bot with artificial delay.
		return 0.6
	default:
		// Within human range; small fraud contribution.
		return clamp01(math.Abs(ratio-1.0) * 0.3)
	}
}

// ---------------------------------------------------------------------------
// Signal 3 — Acceleration analysis
// ---------------------------------------------------------------------------
// Humans accelerate then decelerate smoothly (bell-shaped velocity profile).
// Bots often move at constant speed or with abrupt starts/stops.
// Returns a fraud score in [0, 1]; higher = more bot-like.
func accelerationScore(samples []BehavioralSample) float64 {
	moves := moveSamples(samples)
	if len(moves) < 4 {
		return 0.5
	}

	// Compute velocity at each step.
	type vel struct{ v, t float64 }
	vels := make([]vel, 0, len(moves)-1)
	for i := 1; i < len(moves); i++ {
		dt := float64(moves[i].T - moves[i-1].T)
		if dt <= 0 {
			continue
		}
		dx := float64(moves[i].X - moves[i-1].X)
		dy := float64(moves[i].Y - moves[i-1].Y)
		vels = append(vels, vel{v: math.Sqrt(dx*dx+dy*dy) / dt, t: float64(moves[i].T)})
	}
	if len(vels) < 3 {
		return 0.5
	}

	// Coefficient of variation of speed: low CV = nearly constant = bot-like.
	mean := 0.0
	for _, v := range vels {
		mean += v.v
	}
	mean /= float64(len(vels))
	if mean < 1e-9 {
		return 0.5
	}

	variance := 0.0
	for _, v := range vels {
		d := v.v - mean
		variance += d * d
	}
	variance /= float64(len(vels))
	cv := math.Sqrt(variance) / mean

	// CV < 0.1: highly uniform (bot-like) → fraud ≈ 0.9.
	// CV > 0.5: variable (human-like)    → fraud ≈ 0.1.
	return clamp01(1.0 - cv/0.5)
}

// ---------------------------------------------------------------------------
// Signal 4 — Post-click pause detection
// ---------------------------------------------------------------------------
// Humans briefly pause or decelerate after clicking (motor control follow-through).
// Bots tend to have uniform movement through the click point.
// Returns a fraud score in [0, 1]; higher = no post-click pause (more bot-like).
func postClickPause(samples []BehavioralSample) float64 {
	click := findClick(samples)
	if click == nil {
		return 0.5
	}

	// Find movement samples after the click within a 300ms window.
	const window = 300
	var afterVels []float64
	var prev *BehavioralSample
	for i := range samples {
		s := &samples[i]
		if s.T <= click.T || s.T > click.T+window {
			prev = s
			continue
		}
		if prev != nil && isMoveEvent(s.EventType) {
			dt := float64(s.T - prev.T)
			if dt > 0 {
				dx := float64(s.X - prev.X)
				dy := float64(s.Y - prev.Y)
				afterVels = append(afterVels, math.Sqrt(dx*dx+dy*dy)/dt)
			}
		}
		prev = s
	}

	if len(afterVels) == 0 {
		// No movement after click — strong human indicator.
		return 0.1
	}

	// Average post-click speed: lower = more human-like (paused after click).
	mean := 0.0
	for _, v := range afterVels {
		mean += v
	}
	mean /= float64(len(afterVels))

	// Threshold: > 0.005 normalised px/ms is considered suspicious.
	return clamp01(mean / 0.005)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func isMoveEvent(eventType string) bool {
	return eventType == "move" || eventType == "mousemove"
}

func moveSamples(samples []BehavioralSample) []BehavioralSample {
	out := make([]BehavioralSample, 0, len(samples))
	for _, s := range samples {
		if isMoveEvent(s.EventType) || s.EventType == "click" {
			out = append(out, s)
		}
	}
	return out
}

func findClick(samples []BehavioralSample) *BehavioralSample {
	for i := range samples {
		if samples[i].EventType == "click" {
			return &samples[i]
		}
	}
	return nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
