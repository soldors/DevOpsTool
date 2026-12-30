package main

// SSH UI 打磨回归：卡片容器、侧栏宽度、空态语义、顶栏/底栏与双主题。

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func sshPolishWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	return d
}

func TestSSHUIPolish(t *testing.T) {
	t.Run("SidebarWidthAndCards", func(t *testing.T) {
		d := sshPolishWindow(t)
		d.app.module = moduleSSH
		nightResetSSH(d)
		area := v5WorkArea(1200, 800)
		if got := d.unpx(d.sshSidebarWidth(area)); got != 268 {
			t.Fatalf("SSH sidebar=%d want 268", got)
		}
		side, main := d.sshCards(area)
		if d.unpx(side.Right-side.Left) != 268 {
			t.Fatalf("side card width=%d", d.unpx(side.Right-side.Left))
		}
		if side.Left != area.Left || main.Right != area.Right || side.Top != area.Top || main.Bottom != area.Bottom {
			t.Fatalf("panes are not edge-to-edge: side=%+v main=%+v area=%+v", side, main, area)
		}
		if main.Left-side.Right != 0 {
			t.Fatalf("no gutter is allowed between panes, got %d", main.Left-side.Right)
		}
		if got := d.unpx(d.sshSidebarWidth(v5WorkArea(800, 600))); got != 208 {
			t.Fatalf("compact SSH sidebar=%d want 208", got)
		}
	})

	// SSH 侧栏宽度必须与 SQL / API 完全一致（切换模块 0px 跳动），且随 DPI 等比缩放。
	t.Run("SidebarWidthMatchesSQLAndAPI", func(t *testing.T) {
		for _, dpi := range []int32{96, 144} {
			d := sshPolishWindow(t)
			d.dpi = dpi
			d.app.module = moduleSSH
			nightResetSSH(d)
			wide := v5WorkArea(d.px(1440), d.px(900))
			narrow := v5WorkArea(d.px(800), d.px(600))

			sshWide := d.sshSidebarWidth(wide)
			sshNarrow := d.sshSidebarWidth(narrow)
			if got := d.unpx(sshWide); got != sidebarDefault {
				t.Fatalf("dpi=%d SSH 默认侧栏=%d want %d", dpi, got, sidebarDefault)
			}
			if got := d.unpx(sshNarrow); got != sidebarCompact {
				t.Fatalf("dpi=%d SSH 紧凑侧栏=%d want %d", dpi, got, sidebarCompact)
			}
			// 与 API 侧栏（同一套 sidebarDefault/Compact）逐像素一致。
			if apiW := d.apiSidebarWidth(wide, 0); apiW != sshWide {
				t.Fatalf("dpi=%d SSH(%d) 与 API(%d) 默认宽度不一致", dpi, sshWide, apiW)
			}
			if apiNW := d.apiSidebarWidth(narrow, 0); apiNW != sshNarrow {
				t.Fatalf("dpi=%d SSH(%d) 与 API(%d) 紧凑宽度不一致", dpi, sshNarrow, apiNW)
			}
			// 常量同源：SSH 默认/紧凑直接复用 sidebarDefault / sidebarCompact。
			if uiV4SidebarSSH != sidebarDefault || uiV4SidebarSSHNarrow != sidebarCompact {
				t.Fatalf("SSH 侧栏常量未复用统一值: %d/%d", uiV4SidebarSSH, uiV4SidebarSSHNarrow)
			}
		}
	})

	t.Run("EmptyHostCopy", func(t *testing.T) {
		d := sshPolishWindow(t)
		d.app.module = moduleSSH
		nightResetSSH(d)
		d.app.ssh.hosts = nil
		d.app.ssh.hostFilter = ""
		area := v5WorkArea(1000, 720)
		d.hits.reset()
		d.paintSSH(0, area)
		hits := nightHits(d)
		if len(hits["ssh-host-new-empty"]) != 1 {
			t.Fatalf("empty new-host action=%d", len(hits["ssh-host-new-empty"]))
		}
		title, _ := sshHostsEmptyCopy(false)
		if title != "暂无主机" || strings.Contains(title, "无匹配主机") {
			t.Fatalf("empty title=%q", title)
		}
		if hits := nightHits(d); len(hits["ssh-host"]) != 0 {
			t.Fatal("empty host list should not expose host rows")
		}
		// 有筛选词且无命中：文案切换为「无匹配主机」，不再出现新建空态按钮。
		d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "10.0.0.1", port: "22"}}
		d.app.ssh.hostFilter = "no-such-host"
		d.hits.reset()
		d.paintSSH(0, area)
		if title, _ := sshHostsEmptyCopy(true); title != "无匹配主机" {
			t.Fatalf("filtered title=%q", title)
		}
		if len(nightHits(d)["ssh-host-new-empty"]) != 0 {
			t.Fatal("filtered empty state should not offer create action")
		}
	})

	t.Run("TopActionAndStatusBar", func(t *testing.T) {
		d := sshPolishWindow(t)
		d.app.module = moduleSSH
		nightResetSSH(d)
		d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "10.0.0.1", port: "22", user: "ops"}}
		area := v5WorkArea(1000, 720)
		d.hits.reset()
		d.paintSSH(0, area)
		hits := nightHits(d)
		if len(hits["ssh-host-empty-new"]) != 1 || len(hits["ssh-host-new-top"]) != 0 {
			t.Fatalf("empty new-host action=%d, top action=%d", len(hits["ssh-host-empty-new"]), len(hits["ssh-host-new-top"]))
		}
		if text, _ := d.sshStatusBarSummary(); text == "" || !strings.Contains(text, "未连接") {
			t.Fatalf("idle status=%q", text)
		}
		// 连接态展示 user@host:port · UTF-8。
		d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", title: "worker", status: sshConnected, gen: 1}}
		d.app.ssh.active = 0
		d.hits.reset()
		d.paintSSH(0, area)
		if len(nightHits(d)["ssh-host-new-top"]) != 1 {
			t.Fatal("an open session must restore the top new-host action")
		}
		text, status := d.sshStatusBarSummary()
		if status != sshConnected || !strings.Contains(text, "ops@10.0.0.1:22") || !strings.Contains(text, "UTF-8") {
			t.Fatalf("connected status=%q/%v", text, status)
		}
	})

	t.Run("GDIHandleNoLeak", func(t *testing.T) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		d := sshPolishWindow(t)
		d.app.module = moduleSSH
		nightResetSSH(d)
		d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "10.0.0.1", port: "22", user: "ops"}}
		area := v5WorkArea(1200, 800)
		surface, _, ok := newIconBitmap(0, area.Right)
		if !ok {
			t.Skip("no DIB")
		}
		defer surface.release()
		for i := 0; i < 3; i++ {
			d.paintSSH(surface.dc, area)
		}
		before := gdiHandleCount()
		for i := 0; i < 30; i++ {
			d.paintSSH(surface.dc, area)
		}
		after := gdiHandleCount()
		if after > before+40 {
			t.Fatalf("SSH GDI leak: before=%d after=%d", before, after)
		}
	})

	t.Run("DualThemePaint", func(t *testing.T) {
		area := v5WorkArea(1200, 800)
		for _, dark := range []bool{false, true} {
			d := sshPolishWindow(t)
			d.app.module = moduleSSH
			d.app.theme = newTheme(dark)
			nightResetSSH(d)
			d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "10.0.0.1", port: "22", user: "ops"}}
			d.hits.reset()
			d.paintSSH(0, area)
			if d.ws().Dark != dark {
				t.Fatalf("dark=%v palette=%v", dark, d.ws().Dark)
			}
			if len(nightHits(d)["ssh-host"]) < 1 || len(nightHits(d)["ssh-host-empty-new"]) != 1 {
				t.Fatalf("dark=%v missing host/empty action", dark)
			}
			_, main := d.sshCards(area)
			side, _ := d.sshCards(area)
			if main.Left != side.Right || main.Right != area.Right || main.Top != area.Top || main.Bottom != area.Bottom {
				t.Fatalf("dark=%v invalid main card %+v", dark, main)
			}
		}
	})
}

// TestSSHWorkspaceTabsUnifiedStyle 验证激活 SSH 标签与 SQL/API/追踪共用同一
// 槽底样式：左缘只保留公共圆角边框，不再叠加额外 3px 环境色条。
func TestSSHWorkspaceTabsUnifiedStyle(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		for _, dark := range []bool{false, true} {
			name := itoa(int(dpi)) + "dpi"
			if dark {
				name += "-dark"
			} else {
				name += "-light"
			}
			t.Run(name, func(t *testing.T) {
				d := uiGateWindow(dpi, dark)
				defer p17ReleaseWindowGDI(d, d.painter)
				d.app.module = moduleSSH
				d.app.ssh = newSSHState()
				d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "10.0.0.1", port: "22", user: "ops", env: envProd}}
				d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", title: "worker", status: sshDisconnected, gen: 1}}
				d.app.ssh.active = 0
				edge := d.px(1024)
				surface, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					t.Fatal("SSH tab frame allocation")
				}
				defer surface.release()
				work := box(0, 0, edge, d.px(500))
				d.hits.reset()
				d.paintSSHMain(surface.dc, work)
				var tab wapi.RECT
				found := false
				for _, hit := range d.hits.regions {
					if hit.action.kind == "ssh-sess" && hit.action.n == 0 {
						tab, found = hit.rect, true
						break
					}
				}
				if !found {
					t.Fatal("active SSH tab hit missing")
				}
				pal := d.ws()
				envInk := envRiskColor(d.painter.col(), envProd)
				y := (tab.Top + tab.Bottom) / 2
				at := func(x, y int32) uint32 {
					return pixels[int(y)*int(edge)+int(x)] & 0xffffff
				}
				left := at(tab.Left, y)
				if left != pal.Border {
					t.Fatalf("left edge=%06x want workspace border=%06x", left, pal.Border)
				}
				if left == envInk {
					t.Fatalf("left edge still painted env risk color %06x", envInk)
				}
				for x := tab.Left + 1; x <= tab.Left+d.px(3); x++ {
					if got := at(x, y); got == envInk {
						t.Fatalf("extra env strip at x=%d y=%d color=%06x", x, y, got)
					}
				}
			})
		}
	}
}

var _ = wapi.RECT{}
