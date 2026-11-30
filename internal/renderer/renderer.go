// Package renderer generates 320×240 RGBA frames for the LSDC CAPTCHA pool.
// Each frame shows a ring with an active segment whose colour is driven by
// 3D Perlin noise.
//
// Hard constraints:
//   - MUST use 3D Perlin noise only — sinusoidal functions are FORBIDDEN
//   - Pulse segment: CIELAB DeltaL* ≥ 30 AND DeltaC* ≥ 15 vs background
//   - Decoy segment: CIELAB DeltaL* < 15 vs background
package renderer

import (
	"math"

	lcolor "github.com/lsdc/lsdc/internal/color"
)

// Frame dimensions and ring geometry (pixels).
const (
	Width        = 320
	Height       = 240
	centerX      = Width / 2  // 160
	centerY      = Height / 2 // 120
	ringInner    = 70         // inner radius
	ringOuter    = 100        // outer radius
	segHalfWidth = 30.0       // pulse segment ±30° arc half-width
	noiseScale   = 20.0       // spatial noise sampling denominator
	noiseAmp     = 5.0        // ring boundary noise amplitude (pixels)
)

// Palette — sRGB values derived from fixed CIELAB coordinates.
//
//	background : L*=10,  a*= 0,  b*= 0   → very dark gray
//	pulse      : L*=85,  a*=25,  b*=-20  → light lavender
//	             DeltaL* vs bg ≈ 75 ≥ 30 ✓   DeltaC* vs bg ≈ 32 ≥ 15 ✓
//	decoy      : L*=22,  a*= 5,  b*= 5   → dark warm gray
//	             DeltaL* vs bg ≈ 12 < 15 ✓
var (
	bgR, bgG, bgB          = lcolor.LabToRGB(10, 0, 0)
	pulseR, pulseG, pulseB = lcolor.LabToRGB(85, 25, -20)
	decoyR, decoyG, decoyB = lcolor.LabToRGB(22, 5, 5)
)

// PulseDeltaL returns the CIELAB DeltaL* of the pulse colour vs background.
// Stored as IndexRecord.LuminanceDelta for every pulse frame (≥ 30).
func PulseDeltaL() float64 {
	return lcolor.DeltaL(bgR, bgG, bgB, pulseR, pulseG, pulseB)
}

// DecoyDeltaL returns the CIELAB DeltaL* of the decoy colour vs background.
// Stored as IndexRecord.LuminanceDelta for every decoy frame (< 15).
func DecoyDeltaL() float64 {
	return lcolor.DeltaL(bgR, bgG, bgB, decoyR, decoyG, decoyB)
}

// PulseDeltaC returns the CIELAB DeltaC* (chroma difference) of the pulse
// colour vs background.  Must be ≥ 15.
func PulseDeltaC() float64 {
	return lcolor.DeltaC(bgR, bgG, bgB, pulseR, pulseG, pulseB)
}

// Frame renders a single 320×240 RGBA frame.
//
//   - frameIndex: 0-based index of this frame within the pool
//   - seed:       pool-level seed; offsets the Perlin z-axis so each pool
//     regeneration produces a visually distinct sequence
//   - totalFrames: total frames in the pool (used to compute the sweep angle)
//
// Returns:
//
//	pixels     – raw RGBA bytes (Width*Height*4, packed row-major)
//	deltaL     – DeltaL* of the active segment vs background (IndexRecord field)
//	pulseAngle – degrees [0, 359] where the active segment appears on the ring
func Frame(frameIndex uint32, seed uint64, totalFrames uint32) (pixels []byte, deltaL float32, pulseAngle uint32) {
	// Sweep: frame i maps linearly to [0°, 360°).
	angle := (float64(frameIndex) / float64(totalFrames)) * 360.0
	pulseAngle = uint32(angle) % 360

	// Perlin z coordinate: seed shifts the noise space between pool files.
	z := float64(frameIndex)/20.0 + float64(seed%10000)*0.001

	// A single noise sample at (near-zero, near-zero, z) decides pulse vs decoy.
	// Values > 0.25 → pulse (≈75% of frames); ≤ 0.25 → decoy (≈25%).
	nv := noise3D(0.01, 0.01, z)
	var segR, segG, segB uint8
	var segDeltaL float64
	if nv > 0.25 {
		segR, segG, segB = pulseR, pulseG, pulseB
		segDeltaL = PulseDeltaL()
	} else {
		segR, segG, segB = decoyR, decoyG, decoyB
		segDeltaL = DecoyDeltaL()
	}
	deltaL = float32(segDeltaL)

	pixels = make([]byte, Width*Height*4)
	pf := float64(pulseAngle)

	for py := 0; py < Height; py++ {
		for px := 0; px < Width; px++ {
			dx := float64(px - centerX)
			dy := float64(py - centerY)
			d := math.Sqrt(dx*dx + dy*dy)

			// Perlin noise modulates the ring boundary for an organic look.
			nm := (noise3D(float64(px)/noiseScale, float64(py)/noiseScale, z) - 0.5) * noiseAmp
			inner := float64(ringInner) + nm
			outer := float64(ringOuter) + nm

			var r, g, b uint8
			if d >= inner && d <= outer {
				// Angular position of this ring pixel [0°, 360°).
				theta := math.Atan2(dy, dx) * (180.0 / math.Pi)
				if theta < 0 {
					theta += 360.0
				}
				// Angular distance to pulse centre (handles 360°→0° wrap).
				diff := math.Abs(theta - pf)
				if diff > 180.0 {
					diff = 360.0 - diff
				}
				if diff <= segHalfWidth {
					r, g, b = segR, segG, segB
				} else {
					r, g, b = decoyR, decoyG, decoyB
				}
			} else {
				r, g, b = bgR, bgG, bgB
			}

			idx := (py*Width + px) * 4
			pixels[idx] = r
			pixels[idx+1] = g
			pixels[idx+2] = b
			pixels[idx+3] = 255
		}
	}
	return pixels, deltaL, pulseAngle
}

// ---------------------------------------------------------------------------
// 3D Perlin noise — Ken Perlin's improved algorithm (2002), 2-octave variant.
// No trigonometric functions are used anywhere in this implementation.
// ---------------------------------------------------------------------------

// perm is the doubled permutation table (Perlin's original reference values).
var perm [512]int

func init() {
	ref := [256]int{
		151, 160, 137, 91, 90, 15, 131, 13, 201, 95, 96, 53, 194, 233, 7, 225,
		140, 36, 103, 30, 69, 142, 8, 99, 37, 240, 21, 10, 23, 190, 6, 148,
		247, 120, 234, 75, 0, 26, 197, 62, 94, 252, 219, 203, 117, 35, 11, 32,
		57, 177, 33, 88, 237, 149, 56, 87, 174, 20, 125, 136, 171, 168, 68, 175,
		74, 165, 71, 134, 139, 48, 27, 166, 77, 146, 158, 231, 83, 111, 229, 122,
		60, 211, 133, 230, 220, 105, 92, 41, 55, 46, 245, 40, 244, 102, 143, 54,
		65, 25, 63, 161, 1, 216, 80, 73, 209, 76, 132, 187, 208, 89, 18, 169,
		200, 196, 135, 130, 116, 188, 159, 86, 164, 100, 109, 198, 173, 186, 3, 64,
		52, 217, 226, 250, 124, 123, 5, 202, 38, 147, 118, 126, 255, 82, 85, 212,
		207, 206, 59, 227, 47, 16, 58, 17, 182, 189, 28, 42, 223, 183, 170, 213,
		119, 248, 152, 2, 44, 154, 163, 70, 221, 153, 101, 155, 167, 43, 172, 9,
		129, 22, 39, 253, 19, 98, 108, 110, 79, 113, 224, 232, 178, 185, 112, 104,
		218, 246, 97, 228, 251, 34, 242, 193, 238, 210, 144, 12, 191, 179, 162, 241,
		81, 51, 145, 235, 249, 14, 239, 107, 49, 192, 214, 31, 181, 199, 106, 157,
		184, 84, 204, 176, 115, 121, 50, 45, 127, 4, 150, 254, 138, 236, 205, 93,
		222, 114, 67, 29, 24, 72, 243, 141, 128, 195, 78, 66, 215, 61, 156, 180,
	}
	for i := 0; i < 256; i++ {
		perm[i] = ref[i]
		perm[i+256] = ref[i]
	}
}

func fade(t float64) float64           { return t * t * t * (t*(t*6-15) + 10) }
func lerpf(t, a, b float64) float64    { return a + t*(b-a) }

func grad(hash int, x, y, z float64) float64 {
	h := hash & 15
	u := x
	if h >= 8 {
		u = y
	}
	v := y
	if h >= 4 {
		if h == 12 || h == 14 {
			v = x
		} else {
			v = z
		}
	}
	if h&1 != 0 {
		u = -u
	}
	if h&2 != 0 {
		v = -v
	}
	return u + v
}

// perlin3 returns a single-octave Perlin noise value in approximately [-1, 1].
func perlin3(x, y, z float64) float64 {
	xi := int(math.Floor(x)) & 255
	yi := int(math.Floor(y)) & 255
	zi := int(math.Floor(z)) & 255
	xf := x - math.Floor(x)
	yf := y - math.Floor(y)
	zf := z - math.Floor(z)
	u := fade(xf)
	v := fade(yf)
	w := fade(zf)
	a := perm[xi] + yi
	aa, ab := perm[a]+zi, perm[a+1]+zi
	b := perm[xi+1] + yi
	ba, bb := perm[b]+zi, perm[b+1]+zi
	return lerpf(w,
		lerpf(v,
			lerpf(u, grad(perm[aa], xf, yf, zf), grad(perm[ba], xf-1, yf, zf)),
			lerpf(u, grad(perm[ab], xf, yf-1, zf), grad(perm[bb], xf-1, yf-1, zf))),
		lerpf(v,
			lerpf(u, grad(perm[aa+1], xf, yf, zf-1), grad(perm[ba+1], xf-1, yf, zf-1)),
			lerpf(u, grad(perm[ab+1], xf, yf-1, zf-1), grad(perm[bb+1], xf-1, yf-1, zf-1))),
	)
}

// noise3D returns 2-octave Perlin noise mapped to [0, 1].
// Octaves: amplitude 1.0 at scale 1× and 0.5 at scale 2×; sum normalised.
func noise3D(x, y, z float64) float64 {
	n := perlin3(x, y, z) + 0.5*perlin3(x*2, y*2, z*2)
	// Raw range ≈ [-1.5, 1.5]; map linearly to [0, 1].
	return (n/1.5+1.0) * 0.5
}
