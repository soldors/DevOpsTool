package main

// D21 · 原生消息与界面回归用例。
//
// 覆盖：GDI 双缓冲（paintBuffer）在位深/尺寸变化下的同尺寸去重、局部悬停损伤区域
// 计算、主窗 WS_CLIPCHILDREN 样式（Scintilla 子窗裁剪前提）。用例不依赖网络，可重复运行。
//
// 运行：go test ./cmd/opstool/ -run 'TestD21|TestBufferedPaint|TestHover'

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

// TestD21WindowStyleClipsChildWindows 校验主窗样式包含 WS_CLIPCHILDREN。
func TestD21WindowStyleClipsChildWindows(t *testing.T) {
	style := workbenchWindowStyle()
	if style&xcc.WS_CLIPCHILDREN == 0 {
		t.Fatalf("workbench style %#x missing WS_CLIPCHILDREN", style)
	}
}

// TestD21PaintBufferSameSizeDedup 校验同尺寸/较小尺寸复用同一帧位图，不反复分配。
func TestD21PaintBufferSameSizeDedup(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		t.Skip("no GDI device context")
	}
	defer releaseDC.Call(0, screen)

	var buffer paintBuffer
	defer buffer.release()
	if !buffer.prepare(screen, 64, 48) {
		t.Fatal("initial prepare failed")
	}
	firstBitmap, firstDC := buffer.bitmap, buffer.dc
	if firstBitmap == 0 || firstDC == 0 {
		t.Fatal("buffer handles not set")
	}
	// 同尺寸再次 prepare 应复用。
	if !buffer.prepare(screen, 64, 48) {
		t.Fatal("same-size prepare failed")
	}
	if buffer.bitmap != firstBitmap || buffer.dc != firstDC {
		t.Fatal("same-size prepare reallocated the frame")
	}
	// 较小尺寸也应复用（buffer 已足够大）。
	if !buffer.prepare(screen, 40, 30) {
		t.Fatal("smaller prepare failed")
	}
	if buffer.bitmap != firstBitmap || buffer.dc != firstDC {
		t.Fatal("smaller prepare reallocated the frame")
	}
	// 更大尺寸应重新分配（容量不足）。
	if !buffer.prepare(screen, 128, 96) {
		t.Fatal("larger prepare failed")
	}
	if buffer.bitmap == firstBitmap {
		t.Fatal("larger prepare did not reallocate")
	}
}

// TestD21HoverWalkingBlankAndScintilla 校验：在空白处移动、进入编辑器区域不产生
func TestD21HoverWalkingBlankAndScintilla(t *testing.T) {
	row := wapi.RECT{Left: 10, Top: 10, Right: 100, Bottom: 30}
	button := wapi.RECT{Left: 70, Top: 12, Right: 95, Bottom: 28}
	h := hoverState{regions: []wapi.RECT{row, button}}

	// 空白处移动：无损伤。
	for _, p := range []struct{ x, y int32 }{{500, 500}, {520, 510}, {0, 0}} {
		if _, changed := h.update(p.x, p.y, true); changed {
			t.Fatalf("moving over blank at %d,%d produced damage", p.x, p.y)
		}
	}
	// 进入 row：一次损伤。
	if dirty, changed := h.update(20, 20, true); !changed || dirty != row {
		t.Fatalf("entering row: %+v %v", dirty, changed)
	}
	// row 内移动：无损伤。
	if _, changed := h.update(30, 22, true); changed {
		t.Fatal("motion within row produced damage")
	}
	// 进入嵌套 button：一次损伤。
	if dirty, changed := h.update(72, 20, true); !changed || dirty != button {
		t.Fatalf("entering button: %+v %v", dirty, changed)
	}
	// 离开窗口（active=false）：损伤当前所有活动 hover 区域的并集。
	// 此刻 row 与嵌套 button 都处于活动态（button 在 row 内），并集即 row。
	if dirty, changed := h.update(0, 0, false); !changed || dirty != row {
		t.Fatalf("leaving from button: %+v %v", dirty, changed)
	}
}

// TestD23SplitterClampAndCaptureRecovery 校验分栏比例的边界钳制与失去捕获后的恢复。
func TestD23SplitterClampAndCaptureRecovery(t *testing.T) {
	// 边界钳制：连续上移到达上限后保持不变。
	ratio := 0.80
	for i := 0; i < 10; i++ {
		ratio = clampF(ratio+0.04, 0.12, 0.85)
	}
	if ratio != 0.85 {
		t.Fatalf("upper clamp = %v, want 0.85", ratio)
	}
	ratio = 0.20
	for i := 0; i < 10; i++ {
		ratio = clampF(ratio-0.04, 0.12, 0.85)
	}
	if ratio < 0.12 {
		t.Fatalf("lower clamp = %v, want >= 0.12", ratio)
	}

	// 失去捕获恢复：dragSplit 与 captured 均被清除，且幂等。
	d := &nativeWindow{}
	d.dragSplit = true
	d.splitterCaptured = true
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured {
		t.Fatal("endSplitDrag did not clear drag state")
	}
	d.endSplitDrag() // 再次调用应安全
	if d.dragSplit || d.splitterCaptured {
		t.Fatal("endSplitDrag not idempotent")
	}
}
