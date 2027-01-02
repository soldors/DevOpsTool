package gfx

import "math"

func srgbChannelLuminance(v byte) float64 {
	c := float64(v) / 255.0
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func relativeLuminance(c Color) float64 {
	r := byte((uint32(c) >> 16) & 0xff)
	g := byte((uint32(c) >> 8) & 0xff)
	b := byte(uint32(c) & 0xff)
	return 0.2126*srgbChannelLuminance(r) + 0.7152*srgbChannelLuminance(g) + 0.0722*srgbChannelLuminance(b)
}

// ContrastRatio returns the WCAG 2.x contrast ratio between two colors (>= 1.0).
// Order of arguments does not matter. Pure function; safe for all RGB values.
func ContrastRatio(a, b Color) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}
