package editor

import "testing"

func TestScintillaColorRefDropsAlpha(t *testing.T) {
	if got := toColorRef(0xA1D4A3B2); got != 0x00B2A3D4 {
		t.Fatalf("toColorRef=%#x", got)
	}
}

func TestExecutionIndicatorsClear(t *testing.T) {
	p := &Pane{}
	p.SetExecutionRange(4, 12)
	if p.execStart != 4 || p.execEnd != 12 {
		t.Fatal("execution range not recorded")
	}
	p.ClearExecutionRange()
	if p.execStart != 0 || p.execEnd != 0 {
		t.Fatal("execution range not cleared")
	}
	p.SetFindRanges([][]int{{1, 3}, {5, 9}})
	if len(p.findRanges) != 2 {
		t.Fatal("find ranges not recorded")
	}
	p.ClearFindRanges()
	if len(p.findRanges) != 0 {
		t.Fatal("find ranges not cleared")
	}
}
