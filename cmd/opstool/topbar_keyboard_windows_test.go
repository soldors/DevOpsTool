package main

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestTopBarMouseActionDoesNotReplayOnEnter(t *testing.T) {
	for _, kind := range []string{"theme", "settings"} {
		t.Run(kind, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			t.Setenv("AppData", t.TempDir())
			d := uiGateWindow(96, false)
			defer func() { p17ReleaseWindowGDI(d) }()
			d.hwnd = v22CreateParent(t)
			d.instance = wapi.GetModuleHandleW("")
			wapi.MoveWindow(d.hwnd, 0, 0, 1100, 760, false)
			defer d.closeSettings()
			d.app.module = moduleHome
			d.hits.addFocus(box(10, 10, 30, 30), act(kind, "", 0), kind)
			d.keyboardFocus = true
			d.onMouseUp(20 | 20<<16)
			if kind == "settings" {
				if !d.settingsDlg.open {
					t.Fatal("click did not open settings")
				}
				d.closeSettings()
			} else if !d.app.theme.dark {
				t.Fatal("click did not change theme")
			}
			for i := 0; i < 2; i++ {
				d.onKeyDown(vkReturn)
				if d.settingsDlg.open || kind == "theme" && !d.app.theme.dark {
					t.Fatal("Enter replayed mouse action")
				}
			}
			d.hits.reset()
			d.hits.addFocus(box(10, 10, 30, 30), act(kind, "", 0), kind)
			d.focusIndex = -1
			d.onKeyDown(vkTabKey)
			if !d.onKeyDown(vkReturn) || kind == "settings" && !d.settingsDlg.open || kind == "theme" && d.app.theme.dark {
				t.Fatal("Tab + Enter did not activate button")
			}
		})
	}
}
