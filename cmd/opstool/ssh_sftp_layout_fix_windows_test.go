package main

import (
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func TestSFTPWideRowMetaDoesNotOverlapFilename(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := sftpDrawerWindow(dpi, dark)
			t.Cleanup(func() { p17ReleaseWindowGDI(d) })
			d.layout.workArea = v5WorkArea(d.px(1440), d.px(900))
			sess := d.app.ssh.activeSession()
			sess.sftpPath = "/srv/app"
			sess.sftpEntries = []sftpEntry{
				{name: "logs", isDir: true, mode: 0o755, modTime: time.Date(2026, 12, 26, 12, 0, 0, 0, time.Local)},
				{name: "server-binary-release", size: 204800, mode: 0o644, modTime: time.Date(2026, 12, 26, 13, 0, 0, 0, time.Local)},
			}

			for _, width := range []int32{460, 300} {
				d.app.ssh.sftpW = width
				d.hits.reset()
				surf := testOffscreenSurface(t, d.px(1600))
				d.paintSFTP(surf.dc, d.sshSFTPRect(d.sshTerminalRectForPanel()))

				panel := d.sshSFTPRect(d.sshTerminalRectForPanel())
				_, _, list, _, rowH := d.sftpChromeLayoutFor(panel, sess)
				wantRowH := d.px(32)
				if width == 460 {
					wantRowH = d.px(40)
				}
				if rowH != wantRowH {
					t.Fatalf("%ddpi/dark=%v width=%d rowH=%d want %d", dpi, dark, width, rowH, wantRowH)
				}
				if width == 460 && !d.sftpMetaVisible(list.Right-list.Left) {
					t.Fatalf("%ddpi/dark=%v 宽面板 listW=%d 未开启 showMeta", dpi, dark, list.Right-list.Left)
				}
				wantRows := max(1, int((list.Bottom-list.Top)/wantRowH))
				if got := d.sftpListRows(list); got != wantRows {
					t.Fatalf("%ddpi/dark=%v width=%d sftpListRows=%d want %d (list=%+v rowH=%d)", dpi, dark, width, got, wantRows, list, wantRowH)
				}

				// 目录行与文件行逐行校验几何与元信息墨迹。
				var rows []struct {
					hitRegion
					isDir bool
				}
				for _, h := range d.hits.regions {
					if h.action.kind == "sftp-dir" || h.action.kind == "sftp-file" {
						rows = append(rows, struct {
							hitRegion
							isDir bool
						}{h, h.action.kind == "sftp-dir"})
					}
				}
				if len(rows) != 2 {
					t.Fatalf("可视目录/文件行数=%d want 2 (panel=%+v)", len(rows), panel)
				}
				for _, r := range rows {
					rowR := r.rect
					if rowR.Bottom-rowR.Top != wantRowH {
						t.Fatalf("行命中高度=%d want rowH=%d", rowR.Bottom-rowR.Top, wantRowH)
					}
					cols, _ := sftpPaintRowLayout(rowR, rowH, r.isDir, d.px)
					nameW := max(0, cols.name.Right-cols.name.Left)
					nameRect, metaRect := sftpNameMetaRects(rowR, cols.name.Left, nameW, rowH, d.sftpMetaVisible(rowR.Right-rowR.Left), false, d.px)
					if width == 460 {
						if nameRect.Bottom > metaRect.Top {
							t.Fatalf("名称与元信息纵向叠字: name=%+v meta=%+v", nameRect, metaRect)
						}
						if nameRect.Top < rowR.Top || metaRect.Bottom > rowR.Bottom || metaRect.Top-nameRect.Bottom < 1 {
							t.Fatalf("名称/元信息越出行或未留间距: row=%+v name=%+v meta=%+v", rowR, nameRect, metaRect)
						}
						if sftpInkPixels(surf.dc, metaRect, colorRef(d.painter.col().Panel)) == 0 {
							t.Fatalf("元信息矩形未绘制出文字墨迹: %+v", metaRect)
						}
					}
				}
				// 「..」上级目录行在宽面板下垂直居中且不产生元信息矩形。
				for _, h := range d.hits.regions {
					if h.action.kind != "sftp-parent" {
						continue
					}
					cols, _ := sftpPaintRowLayout(h.rect, rowH, false, d.px)
					nameRect, metaRect := sftpNameMetaRects(h.rect, cols.name.Left, cols.name.Right-cols.name.Left, rowH, d.sftpMetaVisible(h.rect.Right-h.rect.Left), true, d.px)
					if nameRect.Top != h.rect.Top || nameRect.Bottom != h.rect.Bottom || metaRect != (wapi.RECT{}) {
						t.Fatalf("「..」行未在 %d 行高内垂直居中: row=%+v name=%+v meta=%+v", rowH, h.rect, nameRect, metaRect)
					}
				}
			}
		}
	}
}

func TestSFTPBottomReserveCollapsesWhenIdleAndTransferDismiss(t *testing.T) {
	d := sftpDrawerWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.layout.workArea = v5WorkArea(d.px(1280), d.px(760))
	d.app.ssh.sftpW = 300
	sess := d.app.ssh.activeSession()
	sess.sftpPath = "/srv/app"
	sess.sftpEntries = []sftpEntry{{name: "a.txt", size: 10}, {name: "b.txt", size: 20}}

	panel := func() wapi.RECT { return d.sshSFTPRect(d.sshTerminalRectForPanel()) }
	chrome := func() (wapi.RECT, wapi.RECT, int32) {
		_, _, list, footer, rowH := d.sftpChromeLayout(panel())
		return list, footer, rowH
	}

	// 1. 空闲且无多选：底部仅留 10px。
	sess.sftpTrans = nil
	sess.sftpSelectedSet = nil
	list, _, _ := chrome()
	if gap := panel().Bottom - list.Bottom; gap != d.px(10) {
		t.Fatalf("空闲时底部预留=%d want px(10)=%d", gap, d.px(10))
	}

	// 2. 无传输但多选 2 项：底部预留 28px（列表不压「已选 2 项」）。
	sess.sftpSelectedSet = map[string]bool{"a.txt": true, "b.txt": true}
	list, _, _ = chrome()
	if gap := panel().Bottom - list.Bottom; gap != d.px(28) {
		t.Fatalf("多选时底部预留=%d want px(28)=%d", gap, d.px(28))
	}
	sess.sftpSelectedSet = nil

	surf := testOffscreenSurface(t, d.px(1400))
	render := func() {
		d.hits.reset()
		d.paintSFTP(surf.dc, panel())
	}
	findDismiss := func() (hitRegion, bool) {
		for _, h := range d.hits.regions {
			if h.action.kind == "sftp-trans-dismiss" {
				return h, true
			}
		}
		return hitRegion{}, false
	}

	// 3. 进行中的传输：渲染取消按钮而不出现关闭按钮，派发 dismiss 也不得误关。
	sess.sftpTrans = &sftpTransfer{id: "t-91", name: "big.iso", pending: true, progress: 0.4}
	render()
	_, footer, _ := chrome()
	list, _, _ = chrome()
	if list.Bottom > footer.Top {
		t.Fatalf("传输卡片与列表重叠: list=%+v footer=%+v", list, footer)
	}
	if _, ok := findDismiss(); ok {
		t.Fatal("进行中传输不应渲染 sftp-trans-dismiss 关闭按钮")
	}
	d.dispatch(act("sftp-trans-dismiss", "", 0))
	if sess.sftpTrans == nil {
		t.Fatal("进行中的传输被 sftp-trans-dismiss 误关")
	}

	// 4. 传输完成终态：渲染可悬停的 sftp-trans-dismiss，GDI 稳定，点击后立即回收底部空间。
	sess.sftpTrans.pending = false
	sess.sftpTrans.progress = 1
	flushIconGDI.Call()
	render()
	render()
	flushIconGDI.Call()
	gdiBefore := gdiHandleCount()
	render()
	dh, ok := findDismiss()
	if !ok {
		t.Fatal("终态传输卡片缺少 sftp-trans-dismiss 命中")
	}
	if dh.rect.Top < footer.Top || dh.rect.Bottom > footer.Bottom {
		t.Fatalf("dismiss 按钮超出底部传输卡片: %+v footer=%+v", dh.rect, footer)
	}
	// 悬停提示与 tooltip 锚点识别 sftp-trans-dismiss。
	d.paintHover.update((dh.rect.Left+dh.rect.Right)/2, (dh.rect.Top+dh.rect.Bottom)/2, true)
	render()
	if anchor, ok := d.sftpTooltipAnchor(); !ok || anchor.action.kind != "sftp-trans-dismiss" || anchor.label != "关闭提示" {
		t.Fatalf("dismiss 悬停提示未生效: %+v ok=%v", anchor, ok)
	}
	d.paintHover.leave(0)
	render()
	flushIconGDI.Call()
	gdiAfter := gdiHandleCount()
	if gdiAfter > gdiBefore {
		t.Fatalf("SFTP 底部重绘 GDI 净增长: before=%d after=%d", gdiBefore, gdiAfter)
	}

	d.dispatch(act("sftp-trans-dismiss", "", 0))
	if sess.sftpTrans != nil {
		t.Fatal("终态传输未被 sftp-trans-dismiss 清除")
	}
	list, _, _ = chrome()
	if gap := panel().Bottom - list.Bottom; gap != d.px(10) {
		t.Fatalf("关闭传输后底部预留=%d 未恢复为 px(10)=%d", gap, d.px(10))
	}

	// 5. 错误终态同样显示关闭按钮；点击后回收到 10px。
	sess.sftpTrans = &sftpTransfer{id: "t-92", name: "fail.zip", pending: false, err: "连接中断"}
	render()
	if _, ok := findDismiss(); !ok {
		t.Fatal("错误终态传输卡片缺少 sftp-trans-dismiss")
	}
	d.dispatch(act("sftp-trans-dismiss", "", 0))
	if sess.sftpTrans != nil {
		t.Fatal("错误终态传输未被清除")
	}
	list, _, _ = chrome()
	if gap := panel().Bottom - list.Bottom; gap != d.px(10) {
		t.Fatalf("错误终态清除后底部预留=%d want %d", gap, d.px(10))
	}
	t.Logf("SFTP bottom reserve idle=%d multi=%d dismiss reclaim=ok GDI before=%d after=%d", d.px(10), d.px(28), gdiBefore, gdiAfter)
}
