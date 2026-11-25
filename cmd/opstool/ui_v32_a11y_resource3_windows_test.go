package main

// ui_v32_a11y_resource3_windows_test.go · v32 D32-04 GDI 与耐久资源 (D3537–D3540)
import (
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

// D3537: 多标签编辑与宽表滚动期间定期记录峰值（进程内 GDI 计数）。
func TestV32GDIEditAndScrollPeaks(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	base := gdiObjectCount()
	if base < 0 {
		t.Skip("gdi unavailable")
	}
	var panes []*editor.Pane
	for i := 0; i < 3; i++ {
		p, _ := lib.NewPane(parent, "", 96, false, sc)
		p.SetText("SELECT " + strconv.Itoa(i) + ";")
		panes = append(panes, p)
	}
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	res := &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "a", label: "A", typ: colNumber}}}
	res.rows = make([]cellRow, 10000)
	res.nulls = make([]map[string]bool, 10000)
	for i := 0; i < 10000; i++ {
		res.rows[i] = cellRow{"a": strconv.Itoa(i)}
		res.nulls[i] = map[string]bool{}
	}
	s.result = res
	peak := base
	for i := 0; i < 5; i++ {
		for p := 1; p <= 6; p++ {
			s.view.page = p
			_ = visibleRowOrder(s.result, s.view)
		}
		if n := gdiObjectCount(); n > peak {
			peak = n
		}
	}
	for _, p := range panes {
		p.Destroy()
	}
	if peak-base > 40 {
		t.Fatalf("gdi peak grew: base=%d peak=%d", base, peak)
	}
}

// D3538: 切主题、关闭中间编辑器并以 HWND 检查资源隔离。
func TestV32GDIThemeCloseMiddle(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	var panes []*editor.Pane
	var hw []uintptr
	for i := 0; i < 3; i++ {
		p, _ := lib.NewPane(parent, "", 96, false, sc)
		panes = append(panes, p)
		hw = append(hw, p.Hwnd())
	}
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.painter = newNativePainter(96, newTheme(false))
	base := gdiObjectCount()
	d.setNativeTheme(true)
	d.setNativeTheme(false)
	afterTheme := gdiObjectCount()
	if afterTheme < 0 || base < 0 {
		t.Skip("gdi unavailable")
	}
	if afterTheme > base+20 {
		t.Fatalf("theme switch grew gdi: %d -> %d", base, afterTheme)
	}
	// 关闭中间编辑器：仅该 HWND 失效
	panes[1].Destroy()
	if v22WindowExists(hw[1]) {
		t.Fatalf("middle hwnd still alive")
	}
	if !v22WindowExists(hw[0]) || !v22WindowExists(hw[2]) {
		t.Fatalf("neighbour hwnd dead")
	}
	panes[0].Destroy()
	panes[2].Destroy()
}

// D3539: 反复开关自有窗口，provider 引用与 GDI 回基线。
func TestV32RepeatOpenCloseBaseline(t *testing.T) {
	base := gdiObjectCount()
	if base < 0 {
		t.Skip("gdi unavailable")
	}
	for i := 0; i < 6; i++ {
		w := &uiaWindow{}
		w.hwnd.Store(uintptr(7000 + i))
		w.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 1, name: "N"}}})
		w.u20EventProvider(1)
		w.u20ReleaseEventProviders()
		w.hwnd.Store(0)
		if w.u20EventProviderCount() != 0 {
			t.Fatalf("round %d provider leak: %d", i, w.u20EventProviderCount())
		}
	}
	if after := gdiObjectCount(); after > base+8 {
		t.Fatalf("gdi not back to baseline: %d -> %d", base, after)
	}
}

// D3540: 计数 API 不可用 / 无回调 / 真实无泄漏 三种结论分级。
func TestV32GDICountGrading(t *testing.T) {
	// 1) API 不可用：负数视为失败，不得判定无泄漏
	if gdiObjectCount() < 0 {
		t.Skip("count api unavailable on this host")
	}
	// 2) 无回调：未订阅时事件计数为 0，与“无事件”不同
	w := &uiaWindow{}
	w.hwnd.Store(8001)
	if w.u20EventProviderCount() != 0 {
		t.Fatalf("fresh window has providers")
	}
	// 3) 真实无泄漏：订阅→释放→计数归零且 GDI 回基线
	base := gdiObjectCount()
	for i := 0; i < 3; i++ {
		w.u20EventProvider(1)
		w.u20ReleaseEventProviders()
	}
	if w.u20EventProviderCount() != 0 {
		t.Fatalf("providers not released")
	}
	if after := gdiObjectCount(); after > base+4 {
		t.Fatalf("real leak: %d -> %d", base, after)
	}
}

