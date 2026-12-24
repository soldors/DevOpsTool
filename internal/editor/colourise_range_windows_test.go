package editor

import "testing"

func TestColouriseDisplayLines(t *testing.T) {
	start, end := colouriseLines(55, 200, 40, 400, func(line int) int { return line / 4 })
	if start != 48 || end != 64 {
		t.Fatalf("wrapped %d..%d", start, end)
	}
	start, end = colouriseLines(130, 20, 40, 400, func(line int) int { return line + 100 })
	if start != 118 || end != 164 {
		t.Fatalf("folded %d..%d", start, end)
	}
}
