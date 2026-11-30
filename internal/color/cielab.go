// Package color provides CIELAB color conversion and perceptual difference
// utilities. All color comparisons MUST use CIELAB DeltaL* — never RGB-only.
package color

import "math"

// D65 illuminant reference white in XYZ.
const (
	xn = 0.95047
	yn = 1.00000
	zn = 1.08883
)

// Lab holds a CIELAB color triple.
type Lab struct {
	L, A, B float64
}

// RGBToLab converts an 8-bit sRGB color to CIELAB (D65 illuminant).
// Conversion path: sRGB → linear RGB (gamma expansion) → XYZ → Lab.
func RGBToLab(r, g, b uint8) Lab {
	// sRGB → linear (IEC 61966-2-1 gamma expansion)
	rl := linearize(float64(r) / 255.0)
	gl := linearize(float64(g) / 255.0)
	bl := linearize(float64(b) / 255.0)

	// linear RGB → CIE XYZ (sRGB / D65 matrix)
	x := 0.4124564*rl + 0.3575761*gl + 0.1804375*bl
	y := 0.2126729*rl + 0.7151522*gl + 0.0721750*bl
	z := 0.0193339*rl + 0.1191920*gl + 0.9503041*bl

	// XYZ → CIELAB
	return Lab{
		L: 116*labF(y/yn) - 16,
		A: 500 * (labF(x/xn) - labF(y/yn)),
		B: 200 * (labF(y/yn) - labF(z/zn)),
	}
}

// ToLAB converts an 8-bit sRGB color to CIELAB, returning L*, a*, b*
// as separate float64 values. This is the signature from docs/interfaces.md.
func ToLAB(r, g, b uint8) (l, a, bStar float64) {
	lab := RGBToLab(r, g, b)
	return lab.L, lab.A, lab.B
}

// LabToRGB converts a CIELAB color to 8-bit sRGB with gamut clamping.
// Out-of-gamut values are clamped to [0, 255] per channel.
func LabToRGB(l, a, b float64) (uint8, uint8, uint8) {
	// CIELAB → XYZ
	fy := (l + 16) / 116
	fx := a/500 + fy
	fz := fy - b/200

	x := xn * labFInv(fx)
	y := yn * labFInv(fy)
	z := zn * labFInv(fz)

	// XYZ → linear RGB (inverse sRGB / D65 matrix)
	rl := 3.2404542*x - 1.5371385*y - 0.4985314*z
	gl := -0.9692660*x + 1.8760108*y + 0.0415560*z
	bl := 0.0556434*x - 0.2040259*y + 1.0572252*z

	// linear → sRGB + gamut clamp
	return clamp8(gammaCompress(rl) * 255),
		clamp8(gammaCompress(gl) * 255),
		clamp8(gammaCompress(bl) * 255)
}

// DeltaL returns the absolute CIELAB L* (lightness) difference between two
// sRGB colors. This is the primary perceptual difference metric used by LSDC.
func DeltaL(r1, g1, b1, r2, g2, b2 uint8) float64 {
	return math.Abs(RGBToLab(r1, g1, b1).L - RGBToLab(r2, g2, b2).L)
}

// DeltaC returns the absolute chroma difference between two sRGB colors.
// Chroma C* = sqrt(a*² + b*²).
func DeltaC(r1, g1, b1, r2, g2, b2 uint8) float64 {
	lab1 := RGBToLab(r1, g1, b1)
	lab2 := RGBToLab(r2, g2, b2)
	c1 := math.Sqrt(lab1.A*lab1.A + lab1.B*lab1.B)
	c2 := math.Sqrt(lab2.A*lab2.A + lab2.B*lab2.B)
	return math.Abs(c1 - c2)
}

// PulseColor returns an sRGB color for a Perlin noise pulse value in [0, 1].
// Uses a CIELAB-linear lightness ramp (L* 10 → 90) so that the perceptual
// difference is uniform and DeltaL* spans 80 units over the full range.
// Values outside [0, 1] are clamped.
func PulseColor(pulse float64) (uint8, uint8, uint8) {
	if pulse < 0 {
		pulse = 0
	}
	if pulse > 1 {
		pulse = 1
	}
	// L* ∈ [10, 90], a*=0, b*=0 — neutral gray ramp, perceptually uniform.
	l := 10.0 + pulse*80.0
	return LabToRGB(l, 0, 0)
}

// --- internal helpers --------------------------------------------------------

// linearize applies the sRGB → linear gamma expansion.
func linearize(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// gammaCompress applies the linear → sRGB gamma compression.
func gammaCompress(c float64) float64 {
	if c <= 0.0031308 {
		return 12.92 * c
	}
	return 1.055*math.Pow(c, 1.0/2.4) - 0.055
}

// labF is the CIE f() function used in XYZ → Lab.
func labF(t float64) float64 {
	const delta = 6.0 / 29.0 // ≈ 0.20690
	if t > delta*delta*delta {
		return math.Cbrt(t)
	}
	return t/(3*delta*delta) + 4.0/29.0
}

// labFInv is the inverse CIE f() function used in Lab → XYZ.
func labFInv(t float64) float64 {
	const delta = 6.0 / 29.0
	if t > delta {
		return t * t * t
	}
	return 3 * delta * delta * (t - 4.0/29.0)
}

// clamp8 clamps a float64 to [0, 255] and rounds to the nearest uint8.
func clamp8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}
