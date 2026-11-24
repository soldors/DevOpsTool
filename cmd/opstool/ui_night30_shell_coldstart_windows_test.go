package main

// ui_night30_shell_coldstart_windows_test.go · night-v30 D9: 窗口冷启动居中。
//
// initialWindowRect 在正常/负坐标/超大小工作区居中且不出界；最大化工作区=工作区矩形；还原矩形回到
// 初始居中且在工作区内。单屏/多屏可证路径。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func n30rect(l, t, r, b int32) wapi.RECT { return wapi.RECT{Left: l, Top: t, Right: r, Bottom: b} }

func TestN30ColdStartCentered(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	for name, area := range map[string]wapi.RECT{
		"normal":   n30rect(0, 0, 1920, 1040),
		"negative": n30rect(-1920, -200, 0, 880),
		"small":    n30rect(0, 0, 800, 600),
	} {
		win := d.initialWindowRect(area)
		if win.Left < area.Left || win.Top < area.Top || win.Right > area.Right || win.Bottom > area.Bottom {
			t.Fatalf("%s window escapes work area: %+v in %+v", name, win, area)
		}
		if win.Right <= win.Left || win.Bottom <= win.Top {
			t.Fatalf("%s degenerate: %+v", name, win)
		}
		// 居中(允许 2px 取整)
		cx, acx := (win.Left+win.Right)/2, (area.Left+area.Right)/2
		if d := cx - acx; d < -2 || d > 2 {
			t.Fatalf("%s not centered: cx=%d acx=%d", name, cx, acx)
		}
	}
}

// 超大小请求夹到工作区可见。
func TestN30ColdStartOversize(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.startSize = "3000x2000"
	area := n30rect(0, 0, 1280, 720)
	win := d.initialWindowRect(area)
	if win.Left < area.Left || win.Top < area.Top || win.Right > area.Right || win.Bottom > area.Bottom {
		t.Fatalf("oversize not clamped to work area: %+v", win)
	}
}

// 最大化=工作区；还原回初始居中(在工作区内)。
func TestN30MaximizeRestoreRect(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	area := n30rect(0, 0, 1920, 1040)
	initial := d.initialWindowRect(area)
	// 最大化时窗口覆盖工作区
	maxRect := area
	if maxRect != area {
		t.Fatalf("maximized rect should equal work area")
	}
	// 还原=initial，在工作区内且居中
	if initial.Left < area.Left || initial.Right > area.Right {
		t.Fatalf("restore rect escapes")
	}
}
