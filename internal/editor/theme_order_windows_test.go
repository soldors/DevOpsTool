package editor

import "testing"

type recordedSciMessage struct {
	code           uint32
	wParam, lParam uintptr
}

func TestConfigureHidesNativeScrollbars(t *testing.T) {
	var msgs []recordedSciMessage
	p := &Pane{sendHook: func(code uint32, w, l uintptr) int {
		msgs = append(msgs, recordedSciMessage{code, w, l})
		return 0
	}}
	p.configure("select 1", 96, false)
	want := map[uint32]bool{sciSetVScrollbar: false, sciSetHScrollbar: false,
		sciSetScrollWidthTracking: false, sciSetScrollWidth: false}
	for _, m := range msgs {
		if _, ok := want[m.code]; ok {
			want[m.code] = true
		}
	}
	for code, seen := range want {
		if !seen {
			t.Fatalf("missing native-scrollbar message %d", code)
		}
	}
}

func TestVerticalScrollMaxHonorsEndAtLastLine(t *testing.T) {
	if got := verticalScrollMax(120, 20, true); got != 100 {
		t.Fatalf("endAtLast max=%d want=100", got)
	}
	if got := verticalScrollMax(120, 20, false); got != 119 {
		t.Fatalf("allow beyond last max=%d want=119", got)
	}
	if got := verticalScrollMax(5, 20, true); got != 0 {
		t.Fatalf("short document max=%d want=0", got)
	}
}

func TestApplyThemeBufferedTwoPhaseOrder(t *testing.T) {
	var msgs []recordedSciMessage
	p := &Pane{sendHook: func(code uint32, w, l uintptr) int {
		msgs = append(msgs, recordedSciMessage{code, w, l})
		return 0
	}}
	p.gutterDPI = 96
	p.ApplyTheme(true, 96)
	if len(msgs) < 8 {
		t.Fatalf("too few Scintilla messages: %d", len(msgs))
	}
	if msgs[0].code != sciSetRedraw || msgs[0].wParam != 0 {
		t.Fatalf("first message=%+v want SCI_SETREDRAW(0)", msgs[0])
	}
	if msgs[1].code != sciSetBufferedDraw || msgs[1].wParam != 1 {
		t.Fatalf("buffered draw not enabled: %+v", msgs[1])
	}
	if msgs[2].code != sciSetPhasesDraw || msgs[2].wParam != 1 {
		t.Fatalf("two-phase draw not enabled: %+v", msgs[2])
	}
	idxDefaultBack, idxClear, idxColourise, idxLastRedraw := -1, -1, -1, -1
	for i, m := range msgs {
		switch {
		case m.code == sciStyleSetBack && m.wParam == styleDefault:
			idxDefaultBack = i
		case m.code == sciStyleClearAll:
			idxClear = i
		case m.code == sciColourise:
			idxColourise = i
		case m.code == sciSetRedraw && m.wParam == 1:
			idxLastRedraw = i
		}
	}
	if idxDefaultBack < 0 || idxClear < 0 || idxDefaultBack >= idxClear {
		t.Fatalf("STYLE_DEFAULT back must precede STYLE_CLEARALL: default=%d clear=%d", idxDefaultBack, idxClear)
	}
	if idxColourise < 0 || idxColourise > idxLastRedraw {
		t.Fatalf("colourise must run before redraw enable: colour=%d redraw=%d", idxColourise, idxLastRedraw)
	}
	if idxLastRedraw != len(msgs)-1 {
		t.Fatalf("last message is not SCI_SETREDRAW(1): %+v", msgs[len(msgs)-1])
	}
	want := map[uint32]bool{
		sciSetFoldMarginColour: false, sciSetFoldMarginHiColour: false,
		sciSetWhitespaceFore: false, sciSetMarkerFore: false, sciSetMarkerBack: false,
	}
	for _, m := range msgs {
		if _, ok := want[m.code]; ok {
			want[m.code] = true
		}
	}
	for code, seen := range want {
		if !seen {
			t.Fatalf("missing Scintilla theme message %d", code)
		}
	}
}
