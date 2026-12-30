package main

// API 自绘输入框全选高亮的像素级回归：浅/深双主题、三处代表输入框、清除路径。

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func apiSelectAllWindow(t *testing.T, dark bool) *nativeWindow {
	t.Helper()
	d := &nativeWindow{dpi: 96, app: newAppState(), paintHover: &hoverState{}}
	d.app.module = moduleAPI
	d.app.theme = newTheme(dark)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	a := &d.app.api
	a.response = &apiResponse{status: "200 OK", code: 200, body: `{"ok":true}`}
	a.sent = true
	return d
}

func apiSelectAllHit(d *nativeWindow, kind string) (wapi.RECT, int) {
	for i, h := range d.hits.regions {
		if h.action.kind == kind {
			return h.rect, i
		}
	}
	return wapi.RECT{}, -1
}

func apiCountColorPixels(pixels []uint32, edge int32, r wapi.RECT, want uint32) int {
	lo := want & 0xffffff
	n := 0
	for y := max(0, r.Top); y < min(edge, r.Bottom); y++ {
		for x := max(0, r.Left); x < min(edge, r.Right); x++ {
			if pixels[int(y)*int(edge)+int(x)]&0xffffff == lo {
				n++
			}
		}
	}
	return n
}

func apiSelectAllPixelCount(d *nativeWindow, dc uintptr, area wapi.RECT, pixels []uint32, edge int32,
	kind string, want uint32) int {
	// 模拟外壳：绘制前先固定焦点动作，绘制中 hits 才不会丢失焦点判定。
	d.hits.reset()
	d.paintFocusAction = act(kind, "", 0)
	d.paintAPI(dc, area)
	d.paintFocusAction = action{}
	r, _ := apiSelectAllHit(d, kind)
	if r.Right <= r.Left {
		return -1
	}
	return apiCountColorPixels(pixels, edge, r, want)
}

// 浅色与深色下，api-url / api-hkey / api-body 全选后文字区域出现选区色，
// 退格清除后立即消失；选区色与未选中态 c.Canvas 明确不同。
func TestAPIFieldSelectAllVisualPixels(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cases := []struct {
		kind  string
		value string
		setup func(*apiState)
	}{
		{"api-url", "https://httpbin.org/get", func(a *apiState) {
			a.url = "https://httpbin.org/get"
			a.editField = "url"
		}},
		{"api-hkey", "X-Trace-Id", func(a *apiState) {
			a.tab = 1
			a.headers = []apiHeader{{key: "X-Trace-Id", value: "abc"}}
			a.editField = "hkey"
			a.editHeader = 0
		}},
		{"api-body", "{\n  \"ok\": true\n}", func(a *apiState) {
			a.tab = 2
			a.body = "{\n  \"ok\": true\n}"
			a.editField = "body"
		}},
	}
	for _, dark := range []bool{false, true} {
		for _, tc := range cases {
			name := condStr(dark, "dark", "light") + "/" + tc.kind
			t.Run(name, func(t *testing.T) {
				d := apiSelectAllWindow(t, dark)
				tc.setup(&d.app.api)
				c := d.painter.col()
				selBg := apiFieldSelectionBg(c)
				if selBg&0xffffff == c.Canvas&0xffffff {
					t.Fatal("selection color must differ from Canvas")
				}
				edge := d.px(1100)
				surface, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					t.Skip("no DIB")
				}
				defer surface.release()
				area := box(0, 0, edge, d.px(700))

				before := apiSelectAllPixelCount(d, surface.dc, area, pixels, edge, tc.kind, selBg)
				if before < 0 {
					t.Fatalf("hit %s not registered", tc.kind)
				}
				if before != 0 {
					t.Fatalf("baseline selection pixels=%d want 0", before)
				}
				_, idx := apiSelectAllHit(d, tc.kind)
				d.focusIndex = idx
				if !d.apiFieldControl(1) {
					t.Fatal("Ctrl+A control returned false")
				}
				if !d.app.api.inputEdit.selected || !d.apiFieldAllSelected(act(tc.kind, "", 0)) {
					t.Fatal("full selection state not set")
				}
				after := apiSelectAllPixelCount(d, surface.dc, area, pixels, edge, tc.kind, selBg)
				if after < 8 {
					t.Fatalf("selection highlight pixels=%d want >= 8 (bg=%06X canvas=%06X)", after, selBg&0xffffff, c.Canvas&0xffffff)
				}
				// 退格走真实 apiFieldEdit 清除路径。
				if !d.apiFieldEdit("", true) {
					t.Fatal("backspace edit returned false")
				}
				if d.apiFieldAllSelected(act(tc.kind, "", 0)) {
					t.Fatal("selection not cleared after backspace")
				}
				cleared := apiSelectAllPixelCount(d, surface.dc, area, pixels, edge, tc.kind, selBg)
				if cleared != 0 {
					t.Fatalf("selection pixels after backspace=%d want 0", cleared)
				}
			})
		}
	}
}

// 空文本不置选区也不弹提示；按键、鼠标按下、换视图均清除选区。
func TestAPIFieldSelectAllClearPathsAndEmptyField(t *testing.T) {
	d := apiSelectAllWindow(t, false)
	a := &d.app.api
	a.url = "https://httpbin.org/get"
	a.editField = "url"
	edge := d.px(1100)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := box(0, 0, edge, d.px(700))
	d.hits.reset()
	d.paintAPI(surface.dc, area)
	_, idx := apiSelectAllHit(d, "api-url")
	d.focusIndex = idx
	if !d.apiFieldControl(1) || !d.apiFieldAllSelected(act("api-url", "", 0)) {
		t.Fatal("Ctrl+A on non-empty URL should select")
	}
	// 方向键 / Esc 清除。
	for _, key := range []uintptr{vkLeft, vkRight, vkHome, vkEnd, vkEscape, vkTabKey} {
		a.inputEdit.selected = true
		a.inputEdit.target = d.apiEditTarget()
		a.inputEdit.target.field = act("api-url", "", 0)
		d.onKeyDown(key)
		if a.inputEdit.selected {
			t.Fatalf("key %d did not clear selection", key)
		}
	}
	// 鼠标按下清除。
	a.inputEdit.selected = true
	d.onMouseDown(0)
	if a.inputEdit.selected {
		t.Fatal("mouse down did not clear selection")
	}
	// 空文本 Ctrl+A：不置 selected。
	a.url = ""
	a.inputEdit = apiInputEdit{}
	d.hits.reset()
	d.paintAPI(surface.dc, area)
	_, idx = apiSelectAllHit(d, "api-url")
	d.focusIndex = idx
	if !d.apiFieldControl(1) || a.inputEdit.selected {
		t.Fatal("Ctrl+A on empty URL must not select")
	}
	// 换视图 / 切标签后旧 target 自动失效。
	a.url = "https://httpbin.org/get"
	a.inputEdit = apiInputEdit{target: d.apiEditTarget(), selected: true}
	a.viewID++
	if d.apiFieldAllSelected(act("api-url", "", 0)) {
		t.Fatal("stale selection must expire after changing view")
	}
}

// 全选底色统一来自语义色混合，与 SQL 编辑器选区同族且文字对比保持 c.Text。
func TestAPIFieldSelectionBgUsesSemanticBlend(t *testing.T) {
	for _, c := range []colorToken{lightTheme, darkTheme} {
		want := blendColor(c.AccentSoft, c.Accent, 0.24)
		if got := apiFieldSelectionBg(c); got != want {
			t.Fatalf("selection bg=%06X want semantic blend %06X", got, want)
		}
		if want == c.AccentSoft || want == c.Accent || want == c.Canvas {
			t.Fatal("selection bg must be a distinct semantic blend")
		}
	}
}
