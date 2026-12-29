package widget

import (
	"fmt"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type logTestSource struct {
	n, calls int
}

func (s *logTestSource) Len() int { return s.n }
func (s *logTestSource) text(i int) string {
	if i%1000 == 500 {
		return fmt.Sprintf("line %d NEEDLE alpha", i)
	}
	return fmt.Sprintf("line %d message", i)
}
func (s *logTestSource) At(i int) LogEntry {
	s.calls++
	return LogEntry{Time: "12:34:56", Level: LogLevel(i % 4), Text: s.text(i)}
}

type logViewPage struct {
	lv  LogView
	src *logTestSource
}

func (v *logViewPage) Draw(f *host.Frame) {
	v.lv.Draw(f, f.ID(1), 9, rect(f.Px(10), f.Px(40), f.Bounds.Right-f.Px(10), f.Bounds.Bottom-f.Px(10)), v.src)
}
func (*logViewPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func TestLogViewVirtualTailHighlightAndSelection(t *testing.T) {
	for _, prefix := range []string{"Ⱥ", "İ", string([]byte{0xff})} {
		text := prefix + "中文" + prefix + "中文"
		spans := logHighlightSpans(text, "中文")
		if len(spans) != 2 {
			t.Fatalf("missing Unicode matches %v", spans)
		}
		for _, span := range spans {
			if text[span[0]:span[1]] != "中文" {
				t.Fatalf("wrong UTF-8 offsets: %v", spans)
			}
		}
	}
	if spans := logHighlightSpans("needle AND NEEDLE needle", "needle"); len(spans) != 3 || spans[0] != [2]int{0, 6} {
		t.Fatalf("spans %v", spans)
	}
	src := &logTestSource{n: 200000}
	v := &logViewPage{lv: LogView{Follow: true, ShowLineNo: true, Anchor: -1, Active: -1}, src: src}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 620, Height: 340}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		src.calls = 0
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("missing log frame")
		}
		if v.lv.visible <= 0 || v.lv.Offset != 200000-v.lv.visible || src.calls > v.lv.visible {
			t.Fatalf("tail offset=%d visible=%d calls=%d", v.lv.Offset, v.lv.visible, src.calls)
		}
		src.n += 1000
		w.Invalidate()
		w.Snapshot()
		if v.lv.Offset != src.n-v.lv.visible || !v.lv.Follow {
			t.Fatal("follow did not pin to new tail")
		}
		pt := gfx.Point{X: v.lv.view.Left + 20, Y: v.lv.view.Top + 20}
		before := v.lv.Offset
		if !v.lv.Wheel(pt, 120) || v.lv.Offset >= before || v.lv.Follow {
			t.Fatalf("wheel up: %d->%d follow=%v", before, v.lv.Offset, v.lv.Follow)
		}
		if !v.lv.Wheel(pt, -120) || v.lv.Offset != before || !v.lv.Follow {
			t.Fatal("wheel back to bottom did not restore Follow")
		}
		v.lv.Wheel(pt, 120)
		v.lv.ScrollToBottom()
		if !v.lv.Follow || v.lv.Offset != src.n-v.lv.visible {
			t.Fatal("ScrollToBottom")
		}

		ids := map[int]host.WidgetID{}
		for id, i := range v.lv.hits {
			if _, ok := ids[i]; !ok {
				ids[i] = id
			}
		}
		first := v.lv.Offset
		if ids[first] == 0 || !v.lv.Click(ids[first], false) || v.lv.Anchor != first || v.lv.Active != first {
			t.Fatal("single click selection")
		}
		if ids[first+2] == 0 || !v.lv.Click(ids[first+2], true) || v.lv.Active != first+2 {
			t.Fatal("shift selection")
		}
		want := v.src.text(first) + "\n" + v.src.text(first+1) + "\n" + v.src.text(first+2)
		if got := v.lv.SelectedText(src); got != want {
			t.Fatalf("SelectedText %q", got)
		}
		v.lv.Key(host.KeyEvent{Key: 35})
		if v.lv.Active != src.n-1 || !v.lv.Follow {
			t.Fatal("Key End")
		}
		w.Invalidate()
		v.lv.Follow = false
		v.lv.Offset = 500
		w.Invalidate()
		plain := w.Snapshot()
		if plain == nil {
			t.Fatal("plain snapshot")
		}
		v.lv.Highlight = "needle"
		w.Invalidate()
		hi := w.Snapshot()
		if hi == nil || len(hi.Pix) == len(plain.Pix) && string(hi.Pix) == string(plain.Pix) {
			t.Fatal("highlight did not change pixels")
		}
		for range 20 {
			w.Invalidate()
			w.Snapshot()
		}
		g0, u0 := scrollHandleCounts()
		for range 30 {
			w.Invalidate()
			w.Snapshot()
		}
		g1, u1 := scrollHandleCounts()
		if g1 > g0 || u1 > u0 {
			t.Fatalf("log view handles GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		if !strings.Contains(v.lv.SelectedText(src), "line") {
			t.Fatal("selection lost")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
