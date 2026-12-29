package main

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/twgh/xcgui/wapi"
)

func TestConfirmNoticeWrapsLongPathInsideWorkArea(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	path := `C:\OpsTool\` + strings.Repeat(`长工作区目录\`, 60) + "workbench"
	area := box(-640, 0, 640, 480)

	opts := noticeOptions("工作区已在使用", 192, area.Right-area.Left, area.Bottom-area.Top, themeState{})
	n := &confirmNotice{message: "工作区目录\n" + path}
	if opts.Width*2 >= area.Right-area.Left || opts.Height*2 >= area.Bottom-area.Top {
		t.Fatalf("notice exceeds narrow work area: %+v", opts)
	}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(opts, n)
		if err != nil {
			return err
		}
		if w.Snapshot() == nil || n.maxScroll <= 0 {
			return errors.New("missing notice frame or scrollbar")
		}
		if len(n.lines) < 2 || strings.Join(n.lines[1:], "") != path {
			return errors.New("wrapped lines did not preserve the full path")
		}
		dc := acquireDC(0)
		if dc == 0 {
			return errors.New("screen DC unavailable")
		}
		defer freeDC(0, dc)
		fonts := gfx.NewFontSet(w.DPI(), gfx.QualityStandard)
		defer fonts.Close()
		font := fonts.Font(gfx.FontBody)
		for _, line := range n.lines {
			if width, _ := font.MeasureText(dc, line); width > n.width {
				return errors.New("line exceeds text viewport: " + line)
			}
		}
		hwnd, _, _ := user32.NewProc("GetActiveWindow").Call()
		if hwnd == 0 {
			return errors.New("notice never activated")
		}
		for range n.lines {
			wapi.SendMessageW(hwnd, wapi.WM_KEYDOWN, vkDown, 0)
		}
		if n.scroll+n.visible != len(n.lines) || w.Snapshot() == nil {
			return errors.New("keyboard scrolling did not reach the last line")
		}
		wapi.SendMessageW(hwnd, wapi.WM_KEYDOWN, 13, 0)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
