package main

import (
	"math"
	"testing"
)

func luminance(c uint32) float64 {
	ch := func(v uint32) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	r, g, b := (c>>16)&0xFF, (c>>8)&0xFF, c&0xFF
	return 0.2126*ch(r) + 0.7152*ch(g) + 0.0722*ch(b)
}

func contrastRatio(a, b uint32) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestLightThemeContrastThresholds(t *testing.T) {
	if got := contrastRatio(lightTheme.Text, lightTheme.Canvas); got < 10 {
		t.Fatalf("text contrast %.2f < 10:1", got)
	}
	if got := contrastRatio(lightTheme.Muted, lightTheme.Canvas); got < 5.5 {
		t.Fatalf("text-2 contrast %.2f < 5.5:1", got)
	}
	if lightTheme.Text != rgb(0x11, 0x18, 0x27) {
		t.Fatalf("text token=%06X", lightTheme.Text)
	}
	if lightTheme.Muted != rgb(0x4B, 0x55, 0x63) {
		t.Fatalf("text-2 token=%06X", lightTheme.Muted)
	}
	if lightTheme.Border != rgb(0xD8, 0xDE, 0xE9) || lightTheme.SoftBorder != rgb(0xE5, 0xEA, 0xF1) {
		t.Fatalf("border tokens=%06X/%06X", lightTheme.Border, lightTheme.SoftBorder)
	}
}

func TestTabRightSlotStatesMutuallyExclusive(t *testing.T) {
	cases := []struct {
		name                 string
		active, dirty, hover bool
		wantDirty, wantClose bool
	}{
		{"clean-active", true, false, false, false, true},
		{"clean-inactive", false, false, false, false, false},
		{"clean-hover", false, false, true, false, true},
		{"dirty-active", true, true, false, true, false},
		{"dirty-inactive", false, true, false, true, false},
		{"dirty-hover", true, true, true, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dirty, closeX := tabRightSlot(c.active, c.dirty, c.hover)
			if dirty != c.wantDirty || closeX != c.wantClose {
				t.Fatalf("dirty=%v close=%v want %v/%v", dirty, closeX, c.wantDirty, c.wantClose)
			}
			if dirty && closeX {
				t.Fatal("dirty dot and close glyph must not coexist")
			}
		})
	}
}
