package main

// ui_night30_shell_paintbuffer_windows_test.go · night-v30 D11: GDI 双缓冲恢复。
//
// paintBuffer：正常尺寸 prepare=true；非法尺寸(<=0)→false 不破坏既有缓冲(下一帧可恢复)；复用/增大重建；
// release 清空 + GDI 回落；反复 prepare/release 无泄漏。真实窗口重绘/句柄由 paintprobe 另附。

import "testing"

func TestN30PaintBufferRecover(t *testing.T) {
	screen, _, _ := createCompatibleDC.Call(0)
	if screen == 0 { t.Skip("no compatible DC") }
	defer deleteDC.Call(screen)
	var b paintBuffer
	base := gdiObjectCount()
	if !b.prepare(screen, 800, 600) { t.Fatalf("valid prepare failed") }
	if b.dc == 0 { t.Fatalf("dc not set") }
	// 非法尺寸 → false 且不破坏既有
	if b.prepare(screen, 0, 600) || b.prepare(screen, 800, -1) { t.Fatalf("invalid prepare should be false") }
	if b.dc == 0 { t.Fatalf("invalid prepare destroyed buffer") }
	// 复用（较小）
	dcB := b.dc
	if !b.prepare(screen, 600, 400) || b.dc != dcB { t.Fatalf("smaller should reuse") }
	// 增大重建
	if !b.prepare(screen, 1600, 1200) { t.Fatalf("grow failed") }
	if b.width < 1600 || b.height < 1200 { t.Fatalf("grown size wrong") }
	// release
	b.release()
	if b.dc != 0 || b.bitmap != 0 { t.Fatalf("release not cleared") }
	// 反复无泄漏
	for i := 0; i < 20; i++ { b.prepare(screen, 800, 600); b.release() }
	if a := gdiObjectCount(); a > base+4 { t.Fatalf("GDI leaked: %d->%d", base, a) }
}
