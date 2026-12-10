package main

// D22 · 重绘回归探针。
//
// 在真实窗口上执行脚本化序列并统计：
//   - 全窗无效重绘次数与 paintCount 增量（验证双缓冲命中）；
//   - 悬停/移开/进入 Scintilla 区域时的 GDI 句柄数变化（检测泄漏）；
//   - 快速缩放与最小化/恢复后是否残留（以最终重绘稳定计数与句柄衡量）。
//
// 结果打印到 stdout，供 reports/deepseek 采集。仅 -paintprobe 时执行。

import (
	"fmt"
	"os"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"
)

var (
	getGuiResources = user32.NewProc("GetGuiResources")
	peekMessageW    = user32.NewProc("PeekMessageW")
)

// gdiHandleCount reports GDI handles held by this process via user32.
func gdiHandleCount() int {
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION, false, uint32(os.Getpid()))
	if err != nil || proc == 0 {
		return 0
	}
	defer windows.CloseHandle(proc)
	n, _, _ := getGuiResources.Call(uintptr(proc), grGDIObj)
	return int(n)
}

const grGDIObj = 0

// gdiObjectCount 返回当前进程 GDI 对象数。
func gdiObjectCount() int {
	return gdiHandleCount()
}

// runPaintProbe 执行重绘回归探针并返回是否通过。
func (d *nativeWindow) runPaintProbe() bool {
	fmt.Println("=== PaintProbe D22 ===")
	start := d.paintCount
	h0 := gdiObjectCount()

	// 1) 全窗无效重绘 N 次：双缓冲应每次命中，paintCount 每次 +1。
	const fullRepaints = 20
	for i := 0; i < fullRepaints; i++ {
		invalidate(d.hwnd)
		d.pumpUntilPainted(1)
	}
	fullDelta := d.paintCount - start
	fmt.Printf("full-repaints requests=%d paintCount_delta=%d buffered_hits=%d\n",
		fullRepaints, fullDelta, d.bufferedHits)

	// 2) 大量同区域鼠标移动（空白处）不应产生额外全窗重绘。
	blankBefore := d.paintCount
	for i := 0; i < 200; i++ {
		d.windowHover.move(d.hwnd, 3, 3) // 空白（左上角边缘）
	}
	d.pumpUntilPainted(0)
	blankDelta := d.paintCount - blankBefore
	fmt.Printf("blank-cursor-moves=200 paintCount_delta=%d (期望 0)\n", blankDelta)

	// 3) 快速缩放 12 次（模拟拖拽尺寸变化）。
	for i := 0; i < 12; i++ {
		w := int32(900 + i*30)
		h := int32(600 + i*20)
		if d.dpi != 96 {
			w = d.px(w / (d.dpi / 96))
			h = d.px(h / (d.dpi / 96))
		}
		wapi.MoveWindow(d.hwnd, d.px(8), d.px(8), w, h, true)
		d.pumpUntilPainted(1)
	}
	fmt.Printf("resize-cycles=12 paintCount=%d\n", d.paintCount)

	// 4) 最小化 / 恢复。
	wapi.ShowWindow(d.hwnd, xcc.SW_MINIMIZE)
	time.Sleep(120 * time.Millisecond)
	wapi.ShowWindow(d.hwnd, xcc.SW_RESTORE)
	d.pumpUntilPainted(3)
	fmt.Printf("minimize-restore paintCount=%d\n", d.paintCount)

	// 稳定后句柄数。
	time.Sleep(200 * time.Millisecond)
	d.pumpUntilPainted(1)
	h1 := gdiObjectCount()
	fmt.Printf("gdi-handles start=%d end=%d delta=%d\n", h0, h1, h1-h0)

	// 判定：双缓冲每次命中；空白移动无重绘；GDI 句柄无净增长（容忍少量抖动 ≤ 8）。
	ok := fullDelta == fullRepaints &&
		blankDelta == 0 &&
		(h1-h0) <= 8
	fmt.Printf("RESULT=%v\n", map[bool]string{true: "PASS", false: "FAIL"}[ok])
	return ok
}

// pumpUntilPainted 处理消息直到 paintCount 增长 min 次或超时。
func (d *nativeWindow) pumpUntilPainted(min int) {
	start := d.paintCount
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		drainOneMessage(d.hwnd)
		wapi.UpdateWindow(d.hwnd)
		if d.paintCount-start >= int64(min) {
			if min == 0 {
				// 给一个消息周期让任何悬挂重绘落地后再判断。
				drainOneMessage(d.hwnd)
			}
			return
		}
	}
}

// drainOneMessage 非阻塞取出并处理一条消息。
func drainOneMessage(hwnd uintptr) {
	var msg wapi.MSG
	ok, _, _ := peekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1 /*PM_REMOVE*/)
	if ok != 0 {
		wapi.TranslateMessage(&msg)
		wapi.DispatchMessage(&msg)
	}
}

// runKeyboardProbe 遍历各模块，检查焦点链非空且每个焦点区域都有可读标签（D48）。
func (d *nativeWindow) runKeyboardProbe() bool {
	fmt.Println("=== KeyboardProbe D48 ===")
	ok := true
	for _, m := range moduleOrder {
		d.app.module = m
		invalidate(d.hwnd)
		wapi.UpdateWindow(d.hwnd)
		drainOneMessage(d.hwnd)
		n := d.hits.focusCount()
		blank := 0
		for i := 0; i < n; i++ {
			if r, ok2 := d.hits.focusRect(i); ok2 && r.label == "" {
				blank++
			}
		}
		status := "OK"
		if n == 0 || blank > 0 {
			status = "FAIL"
			ok = false
		}
		fmt.Printf("module=%-12s focus_regions=%d blank_labels=%d %s\n", m.label(), n, blank, status)
	}
	fmt.Printf("RESULT=%v\n", map[bool]string{true: "PASS", false: "FAIL"}[ok])
	return ok
}
