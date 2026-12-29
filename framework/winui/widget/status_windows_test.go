package widget

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"golang.org/x/sys/windows"
)

func checkStatusBounds(t *testing.T, f *host.Frame, s *gfx.Surface, r gfx.Rect, draw func()) {
	t.Helper()
	f.Fill(f.Bounds, f.Theme.PageCanvas)
	gfx.Flush()
	before := slices.Clone(s.Pixels())
	draw()
	gfx.Flush()
	width := int(s.Width())
	minX, minY := int32(1<<30), int32(1<<30)
	maxX, maxY := int32(-1), int32(-1)
	for i, p := range s.Pixels() {
		if p == before[i] {
			continue
		}
		x, y := int32(i%width), int32(i/width)
		minX, minY = min(minX, x), min(minY, y)
		maxX, maxY = max(maxX, x), max(maxY, y)
	}
	if maxX < 0 {
		t.Fatal("component painted nothing")
	}
	if minX < r.Left || minY < r.Top || maxX >= r.Right || maxY >= r.Bottom {
		t.Fatalf("paint bbox %d,%d-%d,%d outside %+v", minX, minY, maxX, maxY, r)
	}
}

func TestStatusComponentsThemeAndDPI(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("dpi%d/dark%t", dpi, dark), func(t *testing.T) {
				f, s := feedbackFrame(t, dpi, dark)
				body := strings.Repeat("这是一段需要自动折行的说明文字。", 6)
				badgeRect := rect(f.Bounds.Left+8, f.Bounds.Top+4, f.Bounds.Right-8, f.Bounds.Top+36)
				alertRect := rect(f.Bounds.Left+8, f.Bounds.Top+4, f.Bounds.Right-8, f.Bounds.Top+90)
				emptyRect := rect(f.Bounds.Left+8, f.Bounds.Top+4, f.Bounds.Right-8, f.Bounds.Bottom-12)
				statusRect := rect(f.Bounds.Left, f.Bounds.Bottom-28, f.Bounds.Right, f.Bounds.Bottom)

				for _, tone := range []Tone{ToneNeutral, ToneAccent, ToneSuccess, ToneWarning, ToneDanger} {
					checkStatusBounds(t, f, s, badgeRect, func() {
						if w := Badge(f, badgeRect, "状态提示", tone, true); w <= 0 || w > badgeRect.Right-badgeRect.Left {
							t.Fatalf("badge width %d for tone %d", w, tone)
						}
					})
				}
				checkStatusBounds(t, f, s, alertRect, func() {
					Alert(f, 0, 0, alertRect, "请求失败", body, ToneDanger)
				})
				checkStatusBounds(t, f, s, emptyRect, func() {
					EmptyState(f, 0, 0, emptyRect, "暂无数据", "当前筛选没有匹配的工单，请调整条件后重试", "重新加载")
				})
				checkStatusBounds(t, f, s, statusRect, func() {
					StatusBar(f, statusRect, []StatusItem{
						{Text: "服务正常", Tone: ToneSuccess, Dot: true},
						{Text: strings.Repeat("很长的状态文案", 12), Tone: ToneWarning},
						{Text: "共 128 条", Tone: ToneAccent, Dot: true, Right: true},
						{Text: "100%", Right: true},
					})
				})

				drawAll := func() {
					Badge(f, badgeRect, "状态", ToneAccent, true)
					Alert(f, 0, 0, alertRect, "标题", body, ToneWarning)
					EmptyState(f, 0, 0, emptyRect, "暂无数据", "详情", "")
					StatusBar(f, statusRect, []StatusItem{{Text: "就绪", Tone: ToneSuccess, Dot: true}, {Text: "100%", Right: true}})
					gfx.Flush()
				}
				drawAll()
				get := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
				before, _, _ := get.Call(^uintptr(0), 0)
				for range 30 {
					drawAll()
				}
				after, _, _ := get.Call(^uintptr(0), 0)
				t.Logf("status 30 rounds: GDI %d -> %d", before, after)
				if before == 0 || after > before {
					t.Fatalf("status GDI growth %d -> %d", before, after)
				}
			})
		}
	}
}
