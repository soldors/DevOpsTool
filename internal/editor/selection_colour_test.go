//go:build windows

package editor

import "testing"

func TestSelectionElementIndicesAndAlpha(t *testing.T) {
	if scElementSelectionBackground != 11 || scElementInactiveSelectionColour != 17 {
		t.Fatal("invalid Scintilla selection elements")
	}
	for _, pair := range [][2]uint32{{0xDBEAFE, 0x4F46E5}, {0x1E3A5F, 0x7C78F8}} {
		active := mixEditorColor(pair[0], pair[1], 23)
		inactive := mixEditorColor(pair[0], pair[1], 7)
		if active == inactive || active == pair[0] || inactive == pair[0] {
			t.Fatal("missing selection contrast")
		}
	}
}
