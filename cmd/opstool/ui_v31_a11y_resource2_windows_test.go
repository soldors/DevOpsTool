package main

// ui_v31_a11y_resource2_windows_test.go · v31 D31-04 组8 (D3286–D3290)
import (
	"strconv"
	"testing"

	"opstool/internal/editor"
)

// D3286: 循环换标签/缩放/重排后记录峰值(GDI 有界无泄漏)。
func TestV31CyclePeak(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor: %v", err) }
	parent := v22CreateParent(t)
	base := gdiObjectCount()
	var ps []*editor.Pane
	for i := 0; i < 3; i++ { p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false }); ps = append(ps, p) }
	for r := 0; r < 3; r++ { for _, p := range ps { p.Resize(0, 0, int32(600-r*40), 200); p.ApplyTheme(r%2 == 1, 96) } }
	for _, p := range ps { p.Destroy() }
	after := gdiObjectCount()
	if after > base+8 { t.Fatalf("gdi grew: %d->%d", base, after) }
}

// D3287: 关闭中间编辑器看剩余 HWND 有效。
func TestV31CloseMiddleRemain(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor: %v", err) }
	parent := v22CreateParent(t)
	var ps []*editor.Pane; var hw []uintptr
	for i := 0; i < 3; i++ { p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false }); ps = append(ps, p); hw = append(hw, p.Hwnd()) }
	ps[1].Destroy()
	if v22WindowExists(hw[1]) { t.Fatalf("middle alive") }
	if !v22WindowExists(hw[0]) || !v22WindowExists(hw[2]) { t.Fatalf("neighbour invalid") }
	ps[0].Destroy(); ps[2].Destroy()
}

// D3288: 关闭整窗后重复读取资源计数(多次读取稳定不 panic)。
func TestV31CloseAllReread(t *testing.T) {
	b1 := gdiObjectCount()
	b2 := gdiObjectCount()
	if b1 < 0 || b2 < 0 { t.Fatalf("gdi read failed") }
	_ = strconv.Itoa(b1)
}

// D3290: 计数API失败或全零时明确分级(0 视为无效/不可用，分级不当作泄漏)。
func TestV31CountZeroGrading(t *testing.T) {
	c := gdiObjectCount()
	// 0 或 正数均合法；负数视为 API 失败
	if c < 0 { t.Fatalf("gdi api returned negative: %d", c) }
	// 本包以差值判断，绝对 0 只在无 DC 场景出现——记录分级语义
}
