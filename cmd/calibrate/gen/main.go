// gen produces deterministic synthetic behavioral corpora for calibration.
//
// Usage:
//
//	go run ./cmd/calibrate/gen --out testdata/behavioral
//
// Writes human_corpus.jsonl and bot_corpus.jsonl; each contains 60 labeled
// entries (6 archetypes × 10 seeds).  Output is committed to the repository
// so CI requires no generation step.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
)

// Sample mirrors validator.BehavioralSample without importing internal packages.
type Sample struct {
	T         int64   `json:"t"`
	X         float32 `json:"x"`
	Y         float32 `json:"y"`
	EventType string  `json:"eventType"`
}

// Entry is one labeled corpus line.
type Entry struct {
	Label   string   `json:"label"`
	Samples []Sample `json:"samples"`
}

func main() {
	out := flag.String("out", "testdata/behavioral", "output directory")
	flag.Parse()

	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir: %v\n", err)
		os.Exit(1)
	}

	write(filepath.Join(*out, "human_corpus.jsonl"), buildHuman())
	write(filepath.Join(*out, "bot_corpus.jsonl"), buildBot())
	fmt.Println("corpus written to", *out)
}

func write(path string, entries []Entry) {
	f, err := os.Create(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "create %s: %v\n", path, err)
		os.Exit(1)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			fmt.Fprintf(os.Stderr, "encode: %v\n", err)
			os.Exit(1)
		}
	}
}

// ---------------------------------------------------------------------------
// Human archetypes (6 × 10 seeds = 60 entries)
// ---------------------------------------------------------------------------

func buildHuman() []Entry {
	var out []Entry
	for seed := int64(0); seed < 10; seed++ {
		r := rand.New(rand.NewSource(seed + 100))
		out = append(out, Entry{"human", cautious(r)})
		r = rand.New(rand.NewSource(seed + 200))
		out = append(out, Entry{"human", fast(r)})
		r = rand.New(rand.NewSource(seed + 300))
		out = append(out, Entry{"human", wandering(r)})
		r = rand.New(rand.NewSource(seed + 400))
		out = append(out, Entry{"human", touchpad(r)})
		r = rand.New(rand.NewSource(seed + 500))
		out = append(out, Entry{"human", elderly(r)})
		r = rand.New(rand.NewSource(seed + 600))
		out = append(out, Entry{"human", precise(r)})
	}
	return out
}

// cautious: slow, curved, long post-click pause.
func cautious(r *rand.Rand) []Sample {
	var s []Sample
	var t int64
	x, y := float32(0.1+r.Float64()*0.1), float32(0.8+r.Float64()*0.1)
	for i := 0; i < 14; i++ {
		dt := int64(150 + r.Intn(100))
		t += dt
		angle := math.Pi * (float64(i) / 13.0)
		dx := float32(0.03 + r.Float64()*0.02)
		dy := float32((math.Sin(angle)*0.15 - 0.08) * (1 + r.Float64()*0.3))
		x = clampF(x+dx, 0.05, 0.95)
		y = clampF(y+float32(dy), 0.05, 0.95)
		s = append(s, Sample{t, x, y, "move"})
	}
	t += int64(180 + r.Intn(80))
	s = append(s, Sample{t, 0.5 + float32(r.Float64()*0.1-0.05), 0.5 + float32(r.Float64()*0.1-0.05), "click"})
	return s
}

// fast: quick arc movement, still within 2× Fitts prediction.
func fast(r *rand.Rand) []Sample {
	var s []Sample
	var t int64
	x, y := float32(0.1), float32(0.9)
	for i := 0; i < 8; i++ {
		dt := int64(40 + r.Intn(30))
		t += dt
		angle := math.Pi * (float64(i) / 7.0)
		x = clampF(x+float32(0.05+r.Float64()*0.03), 0.05, 0.95)
		y = clampF(y+float32(math.Sin(angle)*0.08-0.1+r.Float64()*0.04-0.02), 0.05, 0.95)
		s = append(s, Sample{t, x, y, "move"})
	}
	t += int64(35 + r.Intn(25))
	s = append(s, Sample{t, 0.5 + float32(r.Float64()*0.08-0.04), 0.5 + float32(r.Float64()*0.08-0.04), "click"})
	return s
}

// wandering: multiple direction changes, high curvature entropy.
func wandering(r *rand.Rand) []Sample {
	var s []Sample
	var t int64
	x, y := float32(0.2+r.Float64()*0.1), float32(0.8+r.Float64()*0.05)
	for i := 0; i < 18; i++ {
		dt := int64(60 + r.Intn(80))
		t += dt
		// Zigzag with angle perturbation.
		angle := float64(i)*0.7 + r.Float64()*0.5
		x = clampF(x+float32(math.Cos(angle)*0.04+r.Float64()*0.02-0.01), 0.05, 0.95)
		y = clampF(y+float32(math.Sin(angle)*0.04+r.Float64()*0.02-0.01), 0.05, 0.95)
		s = append(s, Sample{t, x, y, "move"})
	}
	t += int64(90 + r.Intn(60))
	s = append(s, Sample{t, 0.5 + float32(r.Float64()*0.1-0.05), 0.5 + float32(r.Float64()*0.1-0.05), "click"})
	return s
}

// touchpad: shorter path, more densely sampled, micro-jitter.
func touchpad(r *rand.Rand) []Sample {
	var s []Sample
	var t int64
	x, y := float32(0.15+r.Float64()*0.1), float32(0.75+r.Float64()*0.1)
	for i := 0; i < 22; i++ {
		dt := int64(20 + r.Intn(20))
		t += dt
		angle := math.Pi * (float64(i) / 21.0)
		jx := float32(r.Float64()*0.006 - 0.003)
		jy := float32(r.Float64()*0.006 - 0.003)
		x = clampF(x+float32(0.017+r.Float64()*0.008)+jx, 0.05, 0.95)
		y = clampF(y+float32(math.Sin(angle)*0.06-0.05)+jy, 0.05, 0.95)
		s = append(s, Sample{t, x, y, "move"})
	}
	t += int64(25 + r.Intn(20))
	s = append(s, Sample{t, 0.5 + float32(r.Float64()*0.06-0.03), 0.5 + float32(r.Float64()*0.06-0.03), "click"})
	return s
}

// elderly: very slow, stops mid-path, long post-click pause.
func elderly(r *rand.Rand) []Sample {
	var s []Sample
	var t int64
	x, y := float32(0.1+r.Float64()*0.05), float32(0.85+r.Float64()*0.05)
	for i := 0; i < 12; i++ {
		// Occasional long pause (hesitation).
		if i == 4 || i == 8 {
			t += int64(400 + r.Intn(300))
		} else {
			t += int64(200 + r.Intn(150))
		}
		angle := math.Pi * (float64(i) / 11.0)
		x = clampF(x+float32(0.035+r.Float64()*0.015), 0.05, 0.95)
		y = clampF(y+float32(math.Sin(angle)*0.12-0.09+r.Float64()*0.04-0.02), 0.05, 0.95)
		s = append(s, Sample{t, x, y, "move"})
	}
	t += int64(250 + r.Intn(100))
	cx := float32(0.5 + r.Float64()*0.08 - 0.04)
	cy := float32(0.5 + r.Float64()*0.08 - 0.04)
	s = append(s, Sample{t, cx, cy, "click"})
	// Post-click: move very slowly (hand shaking slightly).
	for i := 0; i < 3; i++ {
		t += int64(80 + r.Intn(40))
		s = append(s, Sample{t, cx + float32(r.Float64()*0.003-0.0015), cy + float32(r.Float64()*0.003-0.0015), "move"})
	}
	return s
}

// precise: moderate curve, near-perfect Fitts compliance, clean stop after click.
func precise(r *rand.Rand) []Sample {
	var s []Sample
	var t int64
	x, y := float32(0.12+r.Float64()*0.08), float32(0.82+r.Float64()*0.08)
	for i := 0; i < 10; i++ {
		// Velocity profile: bell curve — accelerate then decelerate.
		bellFactor := math.Sin(math.Pi * float64(i+1) / 11.0)
		dt := int64(80/bellFactor + float64(r.Intn(20)))
		if dt > 300 {
			dt = 300
		}
		t += dt
		angle := math.Pi * (float64(i) / 9.0)
		x = clampF(x+float32(0.038*bellFactor+r.Float64()*0.008-0.004), 0.05, 0.95)
		y = clampF(y+float32((math.Sin(angle)*0.1-0.08)*bellFactor+r.Float64()*0.008-0.004), 0.05, 0.95)
		s = append(s, Sample{t, x, y, "move"})
	}
	t += int64(100 + r.Intn(40))
	s = append(s, Sample{t, 0.5 + float32(r.Float64()*0.06-0.03), 0.5 + float32(r.Float64()*0.06-0.03), "click"})
	return s
}

// ---------------------------------------------------------------------------
// Bot archetypes (6 × 10 seeds = 60 entries)
// ---------------------------------------------------------------------------

func buildBot() []Entry {
	var out []Entry
	for seed := int64(0); seed < 10; seed++ {
		r := rand.New(rand.NewSource(seed + 1000))
		out = append(out, Entry{"bot", straightLine(r)})
		r = rand.New(rand.NewSource(seed + 2000))
		out = append(out, Entry{"bot", bezierFake(r)})
		r = rand.New(rand.NewSource(seed + 3000))
		out = append(out, Entry{"bot", instant(r)})
		r = rand.New(rand.NewSource(seed + 4000))
		out = append(out, Entry{"bot", delayed(r)})
		r = rand.New(rand.NewSource(seed + 5000))
		out = append(out, Entry{"bot", noPause(r)})
		r = rand.New(rand.NewSource(seed + 6000))
		out = append(out, Entry{"bot", poissonRandom(r)})
	}
	return out
}

// straightLine: zero curvature, constant speed.
func straightLine(r *rand.Rand) []Sample {
	var s []Sample
	sx := 0.1 + r.Float64()*0.1
	sy := 0.9 - r.Float64()*0.1
	ex := 0.5 + r.Float64()*0.05
	ey := 0.5 + r.Float64()*0.05
	n := 12
	for i := 0; i <= n; i++ {
		t := int64(i) * 50
		frac := float64(i) / float64(n)
		x := float32(sx + (ex-sx)*frac)
		y := float32(sy + (ey-sy)*frac)
		s = append(s, Sample{t, x, y, "move"})
	}
	s = append(s, Sample{int64(n)*50 + 1, float32(ex), float32(ey), "click"})
	return s
}

// bezierFake: smooth mathematical curve but zero noise.
func bezierFake(r *rand.Rand) []Sample {
	var s []Sample
	// Quadratic Bézier: P0, P1 (control), P2 (end).
	p0x, p0y := 0.1+r.Float64()*0.1, 0.9-r.Float64()*0.1
	p1x, p1y := 0.3+r.Float64()*0.1, 0.2+r.Float64()*0.1
	p2x, p2y := 0.5+r.Float64()*0.05, 0.5+r.Float64()*0.05
	n := 14
	for i := 0; i <= n; i++ {
		t := int64(i) * 45
		tt := float64(i) / float64(n)
		x := float32((1-tt)*(1-tt)*p0x + 2*(1-tt)*tt*p1x + tt*tt*p2x)
		y := float32((1-tt)*(1-tt)*p0y + 2*(1-tt)*tt*p1y + tt*tt*p2y)
		s = append(s, Sample{t, x, y, "move"})
	}
	s = append(s, Sample{int64(n)*45 + 1, float32(p2x), float32(p2y), "click"})
	return s
}

// instant: total movement time well below Fitts minimum.
func instant(r *rand.Rand) []Sample {
	var s []Sample
	sx, sy := float32(0.1+r.Float64()*0.1), float32(0.9-r.Float64()*0.1)
	ex, ey := float32(0.5+r.Float64()*0.05), float32(0.5+r.Float64()*0.05)
	for i := 0; i < 5; i++ {
		frac := float32(i) / 4.0
		s = append(s, Sample{int64(i) * 2, sx + (ex-sx)*frac, sy + (ey-sy)*frac, "move"})
	}
	s = append(s, Sample{10, ex, ey, "click"})
	return s
}

// delayed: artificially slowed — ratio > 3× Fitts prediction.
func delayed(r *rand.Rand) []Sample {
	var s []Sample
	sx, sy := float32(0.1+r.Float64()*0.05), float32(0.9-r.Float64()*0.05)
	ex, ey := float32(0.5+r.Float64()*0.03), float32(0.5+r.Float64()*0.03)
	n := 10
	for i := 0; i <= n; i++ {
		frac := float32(i) / float32(n)
		s = append(s, Sample{int64(i) * 800, sx + (ex-sx)*frac, sy + (ey-sy)*frac, "move"})
	}
	s = append(s, Sample{int64(n)*800 + 1, ex, ey, "click"})
	return s
}

// noPause: uniform movement continues straight through the click point.
func noPause(r *rand.Rand) []Sample {
	var s []Sample
	sx, sy := float32(0.1+r.Float64()*0.1), float32(0.9-r.Float64()*0.1)
	ex := float32(0.5 + r.Float64()*0.05)
	ey := float32(0.5 + r.Float64()*0.05)
	n := 14
	for i := 0; i < n; i++ {
		frac := float32(i) / float32(n-1)
		s = append(s, Sample{int64(i) * 50, sx + (ex-sx)*frac, sy + (ey-sy)*frac, "move"})
	}
	// Click in the middle of the sequence.
	clickIdx := n / 2
	s[clickIdx].EventType = "click"
	// Continue moving at same speed after click.
	for i := n; i < n+4; i++ {
		frac := float32(i) / float32(n-1)
		s = append(s, Sample{int64(i) * 50,
			clampF(sx+(ex-sx)*frac, 0.05, 0.95),
			clampF(sy+(ey-sy)*frac, 0.05, 0.95), "move"})
	}
	return s
}

// poissonRandom: uniform-random positions, Poisson-spaced timing.
func poissonRandom(r *rand.Rand) []Sample {
	var s []Sample
	var t int64
	for i := 0; i < 12; i++ {
		// Exponential inter-arrival (Poisson process with λ=1/60ms).
		dt := int64(-60 * math.Log(1-r.Float64()))
		if dt < 1 {
			dt = 1
		}
		t += dt
		s = append(s, Sample{t, float32(r.Float64()), float32(r.Float64()), "move"})
	}
	t += 5
	s = append(s, Sample{t, float32(r.Float64()), float32(r.Float64()), "click"})
	return s
}

func clampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
