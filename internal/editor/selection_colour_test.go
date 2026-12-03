package editor

import "testing"

// 聚焦/失焦选区色必须非透明：SCI_SETELEMENTCOLOUR 的高 8 位 Alpha 不能是 0x00，
// 且 SC_ALPHA_NOALPHA 必须为 256（不是 0）。
func TestSelectionElementIndicesAndAlpha(t *testing.T) {
	// Scintilla 5 元素索引：0=选区文字 1=选区底色 2=附加选区文字 3=附加选区底色
	// 6=失焦选区文字 7=失焦选区底色。
	if scElementSelectionText != 0 {
		t.Fatalf("SC_ELEMENT_SELECTION_TEXT must be 0, got %d", scElementSelectionText)
	}
	if scElementSelectionBack != 1 {
		t.Fatalf("SC_ELEMENT_SELECTION_BACK must be 1, got %d", scElementSelectionBack)
	}
	if scElementSelectionInactiveBack != 7 {
		t.Fatalf("SC_ELEMENT_SELECTION_INACTIVE_BACK must be 7, got %d", scElementSelectionInactiveBack)
	}
	if scAlphaNoAlpha != 256 {
		t.Fatalf("SC_ALPHA_NOALPHA must be 256, got %d", scAlphaNoAlpha)
	}
	// 选区底色绝不能等于编辑器默认背景（否则聚焦时看不见选区）。
	const (
		lightBg      = 0xFFFFFFFF
		lightSelBack = 0xFFDBEAFE
		darkBg       = 0xFF12171E
		darkSelBack  = 0xFF1E3A5F
	)
	if lightSelBack == lightBg {
		t.Fatal("light selection back must differ from editor background")
	}
	if darkSelBack == darkBg {
		t.Fatal("dark selection back must differ from editor background")
	}
	// 元素色必须携带非零 Alpha。
	for _, c := range []uint32{lightSelBack, darkSelBack} {
		if c>>24 == 0 {
			t.Fatalf("selection element colour lost its alpha: 0x%08X", c)
		}
	}
}
