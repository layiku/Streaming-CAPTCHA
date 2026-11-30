package color

import (
	"math"
	"testing"
)

// absf is a local helper for float tolerance checks.
func absf(x float64) float64 { return math.Abs(x) }

// ---- RGBToLab known values --------------------------------------------------

func TestRGBToLab_KnownValues(t *testing.T) {
	tests := []struct {
		name       string
		r, g, b    uint8
		wantL      float64
		wantA      float64
		wantB      float64
		lEps, abEps float64
	}{
		{
			name:  "black",
			r: 0, g: 0, b: 0,
			wantL: 0.0, wantA: 0.0, wantB: 0.0,
			lEps: 1.0, abEps: 1.0,
		},
		{
			name:  "white",
			r: 255, g: 255, b: 255,
			wantL: 100.0, wantA: 0.0, wantB: 0.0,
			lEps: 1.0, abEps: 1.0,
		},
		{
			// sRGB red — well-known reference value: L*≈53.23, a*≈80.11, b*≈67.22
			name:  "red",
			r: 255, g: 0, b: 0,
			wantL: 53.23, wantA: 80.11, wantB: 67.22,
			lEps: 1.0, abEps: 2.0,
		},
		{
			// sRGB blue — reference: L*≈32.30, a*≈79.19, b*≈-107.86
			name:  "blue",
			r: 0, g: 0, b: 255,
			wantL: 32.30, wantA: 79.19, wantB: -107.86,
			lEps: 1.0, abEps: 2.0,
		},
		{
			// mid-gray 128,128,128 — L* should be near 53.39
			name:  "mid-gray",
			r: 128, g: 128, b: 128,
			wantL: 53.39, wantA: 0.0, wantB: 0.0,
			lEps: 1.0, abEps: 1.0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lab := RGBToLab(tc.r, tc.g, tc.b)
			if absf(lab.L-tc.wantL) > tc.lEps {
				t.Errorf("L*: got %.3f, want %.3f ±%.1f", lab.L, tc.wantL, tc.lEps)
			}
			if absf(lab.A-tc.wantA) > tc.abEps {
				t.Errorf("a*: got %.3f, want %.3f ±%.1f", lab.A, tc.wantA, tc.abEps)
			}
			if absf(lab.B-tc.wantB) > tc.abEps {
				t.Errorf("b*: got %.3f, want %.3f ±%.1f", lab.B, tc.wantB, tc.abEps)
			}
		})
	}
}

// ---- ToLAB (interface shim) -------------------------------------------------

func TestToLAB_MatchesRGBToLab(t *testing.T) {
	cases := [][3]uint8{{0, 0, 0}, {255, 255, 255}, {255, 0, 0}, {100, 150, 200}}
	for _, c := range cases {
		lab := RGBToLab(c[0], c[1], c[2])
		l, a, b := ToLAB(c[0], c[1], c[2])
		if l != lab.L || a != lab.A || b != lab.B {
			t.Errorf("ToLAB(%d,%d,%d) mismatch", c[0], c[1], c[2])
		}
	}
}

// ---- Round-trip: RGB → Lab → RGB --------------------------------------------

func TestRoundTrip(t *testing.T) {
	// A selection of representative sRGB colors.
	colors := [][3]uint8{
		{0, 0, 0},
		{255, 255, 255},
		{128, 128, 128},
		{255, 0, 0},
		{0, 255, 0},
		{0, 0, 255},
		{100, 150, 200},
		{50, 80, 30},
	}
	const maxErr = 2 // max per-channel error after round-trip (due to uint8 rounding)
	for _, c := range colors {
		lab := RGBToLab(c[0], c[1], c[2])
		r2, g2, b2 := LabToRGB(lab.L, lab.A, lab.B)
		dr := int(c[0]) - int(r2)
		dg := int(c[1]) - int(g2)
		db := int(c[2]) - int(b2)
		if abs(dr) > maxErr || abs(dg) > maxErr || abs(db) > maxErr {
			t.Errorf("round-trip (%d,%d,%d) → Lab → (%d,%d,%d): delta (%d,%d,%d)",
				c[0], c[1], c[2], r2, g2, b2, dr, dg, db)
		}
	}
}

// ---- Gamut clamping ---------------------------------------------------------

func TestLabToRGB_GamutClamp(t *testing.T) {
	// Lab colors with extreme chroma or lightness that fall outside sRGB gamut.
	cases := []struct {
		name    string
		l, a, b float64
	}{
		{"very high chroma", 50, 200, 100},   // far outside sRGB
		{"negative lightness", -10, 0, 0},    // L < 0
		{"over-bright", 110, 0, 0},           // L > 100
		{"extreme blue", 30, -50, -200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, g, b := LabToRGB(tc.l, tc.a, tc.b)
			// Clamping guarantees no panic and valid uint8 output.
			// Just verify we get valid values (0-255 is inherent in uint8).
			_ = r
			_ = g
			_ = b
		})
	}

	// Specific assertion: very-dark Lab should map to black or near-black.
	r, g, b := LabToRGB(-10, 0, 0)
	if r != 0 || g != 0 || b != 0 {
		t.Errorf("negative L should clamp to black: got (%d,%d,%d)", r, g, b)
	}
}

// ---- DeltaL -----------------------------------------------------------------

func TestDeltaL(t *testing.T) {
	tests := []struct {
		name            string
		r1, g1, b1      uint8
		r2, g2, b2      uint8
		wantApprox      float64
		eps             float64
	}{
		{"black vs white", 0, 0, 0, 255, 255, 255, 100.0, 1.5},
		{"identical", 128, 128, 128, 128, 128, 128, 0.0, 0.1},
		{"symmetric", 255, 0, 0, 0, 0, 255, 0.0, 0.0}, // just check no panic; order doesn't matter
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := DeltaL(tc.r1, tc.g1, tc.b1, tc.r2, tc.g2, tc.b2)
			if d < 0 {
				t.Errorf("DeltaL must be non-negative, got %f", d)
			}
			if tc.name != "symmetric" && absf(d-tc.wantApprox) > tc.eps {
				t.Errorf("DeltaL: got %.3f, want %.3f ±%.1f", d, tc.wantApprox, tc.eps)
			}
		})
	}

	// DeltaL must be symmetric
	d1 := DeltaL(255, 0, 0, 0, 0, 255)
	d2 := DeltaL(0, 0, 255, 255, 0, 0)
	if absf(d1-d2) > 1e-9 {
		t.Errorf("DeltaL must be symmetric: %f vs %f", d1, d2)
	}
}

// ---- DeltaC -----------------------------------------------------------------

func TestDeltaC(t *testing.T) {
	// Neutral gray has C*=0; vivid color has C*>0.
	// DeltaC(gray, red) should be large.
	d := DeltaC(128, 128, 128, 255, 0, 0)
	if d < 50 {
		t.Errorf("DeltaC(gray, red) should be large, got %.3f", d)
	}

	// Same color → DeltaC = 0
	d2 := DeltaC(100, 150, 200, 100, 150, 200)
	if absf(d2) > 1e-9 {
		t.Errorf("DeltaC identical colors should be 0, got %f", d2)
	}

	// DeltaC must be non-negative
	for _, pair := range [][6]uint8{
		{0, 0, 0, 255, 255, 255},
		{255, 0, 0, 0, 255, 0},
		{50, 100, 150, 200, 50, 80},
	} {
		d := DeltaC(pair[0], pair[1], pair[2], pair[3], pair[4], pair[5])
		if d < 0 {
			t.Errorf("DeltaC must be non-negative, got %f", d)
		}
	}
}

// ---- PulseColor + DeltaL >= 30 assertion ------------------------------------

func TestPulseColor_DeltaLRange(t *testing.T) {
	r0, g0, b0 := PulseColor(0.0)
	r1, g1, b1 := PulseColor(1.0)

	dl := DeltaL(r0, g0, b0, r1, g1, b1)
	if dl < 30 {
		t.Errorf("PulseColor DeltaL* over full range must be >= 30, got %.3f", dl)
	}
}

func TestPulseColor_Clamp(t *testing.T) {
	// Values outside [0,1] should not panic and return valid uint8.
	r, g, b := PulseColor(-0.5)
	r2, g2, b2 := PulseColor(1.5)
	_ = r; _ = g; _ = b
	_ = r2; _ = g2; _ = b2
}

func TestPulseColor_Monotonic(t *testing.T) {
	// Lightness of PulseColor should increase monotonically with pulse.
	prev := RGBToLab(PulseColor(0.0)).L
	for i := 1; i <= 10; i++ {
		p := float64(i) / 10.0
		curr := RGBToLab(PulseColor(p)).L
		if curr < prev-1.0 { // allow 1 unit slack for rounding
			t.Errorf("PulseColor not monotonic at pulse=%.1f: L*=%.2f < %.2f", p, curr, prev)
		}
		prev = curr
	}
}

// ---- helper -----------------------------------------------------------------

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
