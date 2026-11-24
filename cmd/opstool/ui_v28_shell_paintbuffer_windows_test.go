package main

// ui_v28_shell_paintbuffer_windows_test.go · day-v28 D13: 双缓冲失败恢复（缓冲契约）。
//
// paintBuffer：正常尺寸 prepare=true(双缓冲命中)；非法尺寸(<=0) → false(下一帧恢复)；已分配足够大则复用；
// 增大则重建；release 后 dc=0 且 GDI 对象回落；反复 prepare/release 不泄漏。真实窗口重绘/最小化补跑 paintprobe。

import "testing"

func TestD28PaintBufferContract(t *testing.T) {
	// 用屏幕兼容 DC 作为 target。
	screen, _, _ := createCompatibleDC.Call(0)
	if screen == 0 {
		t.Skip("no compatible DC")
	}
	defer deleteDC.Call(screen)

	var b paintBuffer
	base := gdiObjectCount()
	// 正常尺寸 → true（创建缓冲）
	if !b.prepare(screen, 800, 600) {
		t.Fatalf("prepare valid size failed")
	}
	if b.dc == 0 {
		t.Fatalf("buffer dc not set")
	}
	// 非法尺寸 → false（可恢复：不破坏已有缓冲）
	if b.prepare(screen, 0, 600) || b.prepare(screen, 800, -1) {
		t.Fatalf("prepare invalid dims should return false")
	}
	if b.dc == 0 {
		t.Fatalf("invalid prepare destroyed existing buffer")
	}
	// 复用：较小尺寸沿用现有缓冲（宽高足够）
	dcBefore := b.dc
	if !b.prepare(screen, 600, 400) {
		t.Fatalf("prepare smaller (reuse) failed")
	}
	if b.dc != dcBefore {
		t.Fatalf("smaller size should reuse buffer dc")
	}
	// 增大：超出当前尺寸 → 重建（新 dc 或同以新尺寸）
	if !b.prepare(screen, 1600, 1200) {
		t.Fatalf("prepare larger (grow) failed")
	}
	if b.width < 1600 || b.height < 1200 {
		t.Fatalf("grown buffer size wrong: %dx%d", b.width, b.height)
	}
	// release → 清空
	b.release()
	if b.dc != 0 || b.bitmap != 0 {
		t.Fatalf("release did not clear buffer")
	}
	// 反复 prepare/release 不泄漏（GDI 回落）
	for i := 0; i < 20; i++ {
		b.prepare(screen, 800, 600)
		b.release()
	}
	after := gdiObjectCount()
	if after > base+4 {
		t.Fatalf("GDI leaked across prepare/release: base=%d after=%d", base, after)
	}
	t.Logf("paintBuffer contract ok: reuse/grow/invalid/release; gdi base=%d after=%d", base, after)
}

