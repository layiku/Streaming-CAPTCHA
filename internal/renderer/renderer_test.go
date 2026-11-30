package renderer

import (
	"testing"
)

func TestFrame_Dimensions(t *testing.T) {
	pixels, _, _ := Frame(0, 0, 360)
	want := Width * Height * 4
	if len(pixels) != want {
		t.Fatalf("pixels length = %d, want %d", len(pixels), want)
	}
}

func TestFrame_Alpha(t *testing.T) {
	pixels, _, _ := Frame(0, 0, 360)
	for i := 3; i < len(pixels); i += 4 {
		if pixels[i] != 255 {
			t.Fatalf("pixel %d alpha = %d, want 255", i/4, pixels[i])
		}
	}
}

func TestPulseDeltaL_MeetsConstraint(t *testing.T) {
	dl := PulseDeltaL()
	if dl < 30 {
		t.Fatalf("PulseDeltaL = %.2f, want ≥ 30", dl)
	}
}

func TestPulseDeltaC_MeetsConstraint(t *testing.T) {
	dc := PulseDeltaC()
	if dc < 15 {
		t.Fatalf("PulseDeltaC = %.2f, want ≥ 15", dc)
	}
}

func TestDecoyDeltaL_MeetsConstraint(t *testing.T) {
	dl := DecoyDeltaL()
	if dl >= 15 {
		t.Fatalf("DecoyDeltaL = %.2f, want < 15", dl)
	}
}

// TestFrame_DeltaLStored verifies that the returned deltaL matches the expected
// value for each frame type (pulse or decoy, determined by noise).
func TestFrame_DeltaLStored(t *testing.T) {
	pDL := float32(PulseDeltaL())
	dDL := float32(DecoyDeltaL())
	for frame := uint32(0); frame < 20; frame++ {
		_, dl, _ := Frame(frame, 42, 360)
		if dl != pDL && dl != dDL {
			t.Errorf("frame %d: deltaL = %v, expected either %v (pulse) or %v (decoy)",
				frame, dl, pDL, dDL)
		}
	}
}

// TestFrame_PulseAngleRange verifies the sweep angle is always in [0, 359].
func TestFrame_PulseAngleRange(t *testing.T) {
	for frame := uint32(0); frame < 360; frame++ {
		_, _, angle := Frame(frame, 0, 360)
		if angle >= 360 {
			t.Errorf("frame %d: pulseAngle = %d, want < 360", frame, angle)
		}
	}
}

// TestNoise3D_Range checks that noise3D stays within [0, 1] for a sample of inputs.
func TestNoise3D_Range(t *testing.T) {
	inputs := [][3]float64{
		{0, 0, 0}, {1, 1, 1}, {0.5, 0.5, 0.5},
		{100, 200, 300}, {-1, -1, -1},
		{0.01, 0.01, 18.0}, // typical producer call
	}
	for _, inp := range inputs {
		v := noise3D(inp[0], inp[1], inp[2])
		if v < 0 || v > 1 {
			t.Errorf("noise3D(%v) = %f, want in [0, 1]", inp, v)
		}
	}
}

// TestNoise3D_NotConstant checks that the noise varies.
func TestNoise3D_NotConstant(t *testing.T) {
	v0 := noise3D(0.01, 0.01, 0.0)
	v1 := noise3D(0.01, 0.01, 5.0)
	v2 := noise3D(0.01, 0.01, 10.0)
	if v0 == v1 && v1 == v2 {
		t.Error("noise3D returned constant value — implementation is broken")
	}
}
