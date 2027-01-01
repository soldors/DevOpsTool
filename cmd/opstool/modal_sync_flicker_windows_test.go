package main

// modal_sync_flicker_windows_test.go · 双窗口模态弹窗同步闪现/残影回归。
//
// 覆盖：
//  1. 遮罩层（backdrop）内部不得再提交不透明卡片底色，避免卡片窗迟到/早退
//     一帧时屏幕上闪出纯白空卡片或残留白板；
//  2. 卡片与遮罩打开后同时可见且卡片严格位于遮罩之上，关闭后两者立即同时
//     不可见、主窗恢复 enabled 且不沉底。

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

type backdropCapture struct {
	hwnd   uintptr
	w, h   int32
	card   wapi.RECT
	pixels []uint32
}

func newModalSyncWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	disableWindowTransitions(d.hwnd)
	wapi.SetWindowPos(d.hwnd, 0, 120, 120, 1000, 720, 0x0040|0x0004) // SWP_SHOWWINDOW|SWP_NOZORDER
	return d
}

func captureBackdrop(t *testing.T) *backdropCapture {
	t.Helper()
	cap := &backdropCapture{}
	prev := modalBackdropProbe
	modalBackdropProbe = func(hwnd uintptr, pixels []uint32, w, h int32, card wapi.RECT) {
		cap.hwnd, cap.w, cap.h, cap.card, cap.pixels = hwnd, w, h, card, pixels
	}
	t.Cleanup(func() { modalBackdropProbe = prev })
	return cap
}

type modalPairCase struct {
	name  string
	open  func(d *nativeWindow)
	close func(d *nativeWindow)
	hwnd  func(d *nativeWindow) (uintptr, uintptr)
	// owned 标记 WinUI owned 弹窗：无独立遮罩窗，遮罩语义 = 属主被禁用。
	owned bool
}

func modalPairCases() []modalPairCase {
	return []modalPairCase{
		{
			name: "confirm",
			open: func(d *nativeWindow) {
				d.showConfirm(2, "退出 OpsTool", "确定要退出 OpsTool 吗？", "退出", 0)
			},
			close: func(d *nativeWindow) { d.closeConfirm() },
			hwnd:  func(d *nativeWindow) (uintptr, uintptr) { return d.confirm.hwnd, d.confirm.backdrop },
		},
		{
			name: "modal",
			open: func(d *nativeWindow) {
				d.showModal(modalInput, "新建表", "scope", "orders", "", false, "", "", "创建", nil)
			},
			close: func(d *nativeWindow) { d.closeModal() },
			hwnd:  func(d *nativeWindow) (uintptr, uintptr) { return d.modal.hwnd, d.modal.backdrop },
		},
		{
			name:  "connection",
			open:  func(d *nativeWindow) { d.openConnectionDialog() },
			close: func(d *nativeWindow) { d.closeModal() },
			hwnd:  func(d *nativeWindow) (uintptr, uintptr) { return d.modal.hwnd, d.modal.backdrop },
		},
		{
			name:  "ssh-host",
			open:  func(d *nativeWindow) { d.openSSHHostForm() },
			close: func(d *nativeWindow) { d.closeModal() },
			hwnd: func(d *nativeWindow) (uintptr, uintptr) {
				h, _, _ := getWindow.Call(d.hwnd, 6) // GW_ENABLEDPOPUP
				return h, 0
			},
			owned: true,
		},
	}
}

func TestBackdropHasNoOpaqueWhiteCardFill(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	for _, tc := range modalPairCases() {
		t.Run(tc.name, func(t *testing.T) {
			d := newModalSyncWindow(t)
			cap := captureBackdrop(t)
			tc.open(d)
			dialog, backdrop := tc.hwnd(d)
			if tc.owned {
				// WinUI owned 弹窗：无独立遮罩窗；可见性 = 弹窗可见 + 属主禁用。
				if dialog == 0 {
					t.Fatalf("owned modal not created: dialog=%#x", dialog)
				}
				if !wapi.IsWindowVisible(dialog) {
					t.Fatal("owned modal not visible after open")
				}
				if isWindowEnabledTest(d.hwnd) {
					t.Fatal("owner must be disabled while the owned modal is open")
				}
				return
			}
			if dialog == 0 || backdrop == 0 {
				t.Fatalf("modal pair not created: dialog=%#x backdrop=%#x", dialog, backdrop)
			}
			defer tc.close(d)
			if cap.hwnd != backdrop || len(cap.pixels) != int(cap.w)*int(cap.h) {
				t.Fatalf("backdrop pixels were not captured: hwnd=%#x backdrop=%#x len=%d", cap.hwnd, backdrop, len(cap.pixels))
			}
			card := cap.card
			if card.Right <= card.Left || card.Bottom <= card.Top {
				t.Fatalf("invalid card rect: %+v", card)
			}
			ctx, cty := (card.Left+card.Right)/2, (card.Top+card.Bottom)/2
			surfaceFill := uint32(0xFF000000) | (d.ws().Surface & 0x00FFFFFF)
			// 卡片内部（中心及周围一小块）不得是不透明的 Surface 白板；
			// 实际实现保持完全透明，由卡片窗在同一帧自行绘制不透明表面。
			for _, off := range [][2]int32{{0, 0}, {-4, 0}, {4, 0}, {0, -4}, {0, 4}} {
				x, y := ctx+off[0], cty+off[1]
				if x < 0 || y < 0 || x >= cap.w || y >= cap.h {
					continue
				}
				px := cap.pixels[int(y)*int(cap.w)+int(x)]
				if px == surfaceFill || px>>24 == 0xFF {
					t.Fatalf("backdrop interior (%d,%d) is opaque card fill: %#08x", x, y, px)
				}
			}
			// 卡片外仍必须有半透明遮罩，且紧邻卡片边缘能看到更深的软阴影。
			maskX, maskY := int32(2), int32(2)
			if insideRect(card, maskX, maskY) {
				maskX, maskY = 0, 0
			}
			mask := cap.pixels[int(maskY)*int(cap.w)+int(maskX)]
			maskA := mask >> 24
			if maskA == 0 || maskA == 0xFF {
				t.Fatalf("outside-card backdrop alpha=%d, want translucent dim mask", maskA)
			}
			shadowX := card.Left - 3
			if shadowX < 0 {
				shadowX = card.Right + 3
			}
			if shadowX >= 0 && shadowX < cap.w {
				shadowA := cap.pixels[int(cty)*int(cap.w)+int(shadowX)] >> 24
				if shadowA < maskA || shadowA == 0 {
					t.Fatalf("card edge shadow alpha=%d lighter than base mask alpha=%d", shadowA, maskA)
				}
			}
		})
	}
}

func TestModalPairVisibilityAtomicOpenAndClose(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	for _, tc := range modalPairCases() {
		t.Run(tc.name, func(t *testing.T) {
			d := newModalSyncWindow(t)
			if !isWindowEnabledTest(d.hwnd) {
				t.Fatal("main window should start enabled")
			}
			forceForegroundWindow(d.hwnd)
			fgCapable := false
			if fg, _, _ := modalGetForeground.Call(); fg == d.hwnd {
				fgCapable = true
			}
			tc.open(d)
			dialog, backdrop := tc.hwnd(d)
			closed := false
			defer func() {
				if !closed {
					tc.close(d)
					pumpMessages()
				}
			}()
			if tc.owned {
				// WinUI owned 弹窗：原子可见性 = 弹窗可见 + 属主禁用；关闭后立即还原。
				if dialog == 0 {
					t.Fatalf("owned modal not created: dialog=%#x", dialog)
				}
				if !wapi.IsWindowVisible(dialog) {
					t.Fatal("owned modal not visible after open")
				}
				if isWindowEnabledTest(d.hwnd) {
					t.Fatal("owner must be disabled while the owned modal is open")
				}
				tc.close(d)
				closed = true
				if wapi.IsWindowVisible(dialog) {
					t.Fatal("owned modal still visible after close")
				}
				if !isWindowEnabledTest(d.hwnd) {
					t.Fatal("main window must be enabled immediately after owned modal close")
				}
				pumpMessages()
				return
			}
			if dialog == 0 || backdrop == 0 {
				t.Fatalf("modal pair not created: dialog=%#x backdrop=%#x", dialog, backdrop)
			}
			if !wapi.IsWindowVisible(dialog) || !wapi.IsWindowVisible(backdrop) {
				t.Fatalf("modal pair not visible together after open: dialog=%v backdrop=%v",
					wapi.IsWindowVisible(dialog), wapi.IsWindowVisible(backdrop))
			}
			next, _, _ := modalGetWindow.Call(dialog, 2 /*GW_HWNDNEXT*/)
			if next != backdrop {
				t.Fatalf("card must sit directly above backdrop: GW_HWNDNEXT(dialog)=%#x want backdrop=%#x", next, backdrop)
			}
			tc.close(d)
			closed = true
			if wapi.IsWindowVisible(dialog) || wapi.IsWindowVisible(backdrop) {
				t.Fatalf("modal pair still visible after close: dialog=%v backdrop=%v",
					wapi.IsWindowVisible(dialog), wapi.IsWindowVisible(backdrop))
			}
			if !isWindowEnabledTest(d.hwnd) {
				t.Fatal("main window must be enabled immediately after modal pair close")
			}
			if alive, _, _ := modalIsWindow.Call(d.hwnd); alive == 0 {
				t.Fatal("main window destroyed unexpectedly")
			}
			if fgCapable {
				if fg, _, _ := modalGetForeground.Call(); fg != d.hwnd {
					t.Fatalf("main window sank after close: foreground=%#x want=%#x", fg, d.hwnd)
				}
			}
			pumpMessages()
		})
	}
}

// TestNoEarlyBackdropShowInModalOpeners 静态守护：生产代码里任何弹窗入口都不得
// 在卡片显示前裸调 showWindowNative.Call(backdrop, 4)。
func TestNoEarlyBackdropShowInModalOpeners(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "showWindowNative.Call(backdrop, 4)") {
			t.Fatalf("%s still shows backdrop before the card", file)
		}
	}
}
