package main

import (
	"context"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

func sshSidebarTestHit(t *testing.T, d *nativeWindow, kind, id string) hitRegion {
	t.Helper()
	for _, hit := range d.hits.regions {
		if hit.action.kind == kind && (id == "" || id == hit.action.a) {
			return hit
		}
	}
	t.Fatalf("missing hit %s %q", kind, id)
	return hitRegion{}
}

func sshSidebarTestPoint(r wapi.RECT) wapi.POINT {
	return wapi.POINT{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
}

func TestSSHSidebarEmptyAlignNativeSearchAndHostRows(t *testing.T) {
	d, active := sshViewportNativeWindow(t)
	d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{id: "key", name: "Key", host: "localhost", user: "ops", port: "22", authKind: sshAuthKey})
	d.newSSHSession("key") // The connected host is no longer the active tab.
	d.app.ssh.sideW = sshSideMin
	for _, dpi := range []int32{96, 120, 144, 192} {
		d.dpi = dpi
		for _, dark := range []bool{false, true} {
			d.ApplyThemeAtomic(ThemeMode(dark))
			d.painter.release()
			d.painter = newNativePainter(dpi, d.app.theme)
			d.refreshSidebarFilterFonts()
			width := d.px(1000)
			area := v5WorkArea(width, d.px(680))
			surface, pixels, ok := newIconBitmap(0, width)
			if !ok {
				t.Fatal("allocate sidebar bitmap")
			}
			func() {
				defer surface.release()
				paint := func() {
					d.hits.reset()
					d.paintSSH(surface.dc, area)
					flushIconGDI.Call()
				}
				paint()
				pal := d.v4Panel()
				pixel := func(x, y int32) uint32 { return pixels[y*width+x] & 0xffffff }
				for _, id := range []string{"h1", "key"} {
					row := sshSidebarTestHit(t, d, "ssh-host", id).rect
					more := sshSidebarTestHit(t, d, "ssh-host-more", id)
					pt := sshSidebarTestPoint(more.rect)
					if h, _ := d.hits.at(pt.X, pt.Y); h.action.kind != "ssh-host-more" {
						t.Fatal("host row covers More button")
					}
					badge := box(row.Left+d.px(9), (row.Top+row.Bottom-d.px(BadgeSize))/2, d.px(BadgeSize), d.px(BadgeSize))
					want := pal.Accent
					if id == "key" {
						want = rgb(0x27, 0x68, 0x87)
					}
					if got := pixel((badge.Left+badge.Right)/2, badge.Top+d.px(2)); got != want {
						t.Fatalf("dpi=%d dark=%v %s badge fill %06x, want %06x", dpi, dark, id, got, want)
					}
					var white int
					for y := badge.Top + d.px(4); y < badge.Bottom-d.px(4); y++ {
						for x := badge.Left + d.px(2); x < badge.Right-d.px(2); x++ {
							if pixel(x, y) == 0xffffff {
								white++
							}
						}
					}
					if white == 0 {
						t.Fatalf("badge %s has no label ink", id)
					}
					if green := pixel(badge.Right-d.px(1), badge.Bottom-d.px(1)) == pal.Green; green != (id == active.hostID) {
						t.Fatalf("badge %s online marker=%t", id, green)
					}
				}
				hits := nightHits(d)
				if len(hits["ssh-host-probe"]) != 0 || !reflect.DeepEqual(hits["ssh-sidebar-tab"], []string{"主机", "片段", "历史"}) {
					t.Fatalf("sidebar footer or removed shortcut: %v", hits)
				}
				for _, h := range d.hits.regions {
					if h.action.kind == "ssh-sidebar-tab" && (h.rect.Bottom-h.rect.Top != d.px(v4TabBtnH) || h.rect.Right-h.rect.Left < textWidth(surface.dc, d.painter.font(FontBody), h.label)+d.px(8)) {
						t.Fatalf("footer label %q is clipped at DPI %d", h.label, dpi)
					}
				}

				edit := d.sidebarFilterEdit(sidebarFilterSSH)
				var client wapi.RECT
				if edit == 0 || !wapi.GetClientRect(edit, &client) || blockedRect(client) {
					t.Fatal("missing native search EDIT")
				}
				cue := d.sidebarFilterCue(sidebarFilterSSH)
				font := flatEditBoundFont(edit)
				refWidth := client.Right + d.px(24)
				if cue != "筛选主机名 / 地址 / 端口" || textWidth(surface.dc, font, cue)+d.px(4) > client.Right {
					t.Fatalf("dpi=%d dark=%v: complete cue %q does not fit in %d px", dpi, dark, cue, client.Right)
				}
				child, childPixels, ok := newIconBitmap(0, refWidth)
				if !ok {
					t.Fatal("allocate child bitmap")
				}
				defer child.release()
				// Read actual native EDIT output, then compare with a wider reference
				// rendering of the complete placeholder in the same theme and font.
				actual, ref, ok := newIconBitmap(0, refWidth)
				if !ok {
					t.Fatal("allocate reference bitmap")
				}
				defer actual.release()
				searchFill := d.ideSearchFill()
				d.painter.fillRect(actual.dc, box(0, 0, refWidth, client.Bottom), searchFill)
				d.painter.textLeft(actual.dc, box(d.px(2), 0, refWidth-d.px(4), client.Bottom), font, pal.Text3, cue)
				flushIconGDI.Call()
				paintChild := func() []uint32 {
					d.painter.fillRect(child.dc, client, 0xff00ff)
					wapi.SendMessageW(edit, 0x0318, child.dc, 0xC)
					flushIconGDI.Call()
					return slices.Clone(childPixels[:refWidth*client.Bottom])
				}
				got := paintChild()
				ink := 0
				for y := int32(0); y < client.Bottom; y++ {
					for x := int32(0); x < client.Right; x++ {
						i := y*refWidth + x
						if got[i]&0xffffff != ref[i]&0xffffff {
							t.Fatalf("dpi=%d dark=%v: EDIT differs from full cue at (%d,%d): %06x vs %06x", dpi, dark, x, y, got[i]&0xffffff, ref[i]&0xffffff)
						}
						if got[i]&0xffffff != searchFill {
							ink++
						}
					}
				}
				editRect := d.sidebarFilter.sshRect
				if ink < 30 || pixel(editRect.Left-1, editRect.Top+1) != searchFill || got[0]&0xffffff != searchFill {
					t.Fatalf("dpi=%d dark=%v: shell and EDIT do not share a background", dpi, dark)
				}
				wapi.SendMessageW(edit, wapi.WM_CHAR, ' ', 1)
				typed := paintChild()
				for y := int32(0); y < client.Bottom; y++ {
					for x := int32(0); x < client.Right; x++ {
						if typed[y*refWidth+x]&0xffffff != searchFill {
							t.Fatalf("dpi=%d dark=%v: typed EDIT retained cue or used a different background at (%d,%d): %06x", dpi, dark, x, y, typed[y*refWidth+x]&0xffffff)
						}
					}
				}
				paint()
				sshSidebarTestHit(t, d, "ssh-host-filter-clear", "")
				wapi.SendMessageW(edit, wapi.WM_KEYDOWN, vkEscape, 1)
				if nativeEditText(edit) != "" || d.sidebarFilterKeyword(sidebarFilterSSH) != "" {
					t.Fatal("Esc did not clear the real EDIT")
				}
			}()
		}
	}
}

func TestSSHSidebarEmptyAlignGroupedMenusAndCredentialLifecycle(t *testing.T) {
	d, _ := sshViewportNativeWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	d.liveDataDir = t.TempDir()
	creds, err := credentials.Open(filepath.Join(d.liveDataDir, "creds.json"), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{creds: creds}
	const originalRef core.CredentialRef = "cred://ssh/worker"
	if err := creds.Put(originalRef, credentials.KindUserPass, map[string]string{"username": "root", "password": "test"}); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts[0].credRef = string(originalRef)
	d.app.api.collections = []apiCollection{{reqs: []apiRequestSpec{{credRef: string(originalRef)}}}}
	if d.sshHostOwnsCredential(d.app.ssh.hosts[0]) {
		t.Fatal("a credential used by an API request cannot be changed or deleted by SSH")
	}
	d.app.api.collections = nil
	d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{id: "other", name: "Other", host: "test.invalid", port: "22", user: "ops", authKind: sshAuthKey})
	paint := func() { d.hits.reset(); d.paintSSHHosts(0, box(0, 0, 268, 610)) }
	t.Cleanup(func() { d.closeMenuPopup(); d.closeConfirm(); pumpMessages() })
	paint()
	row := sshSidebarTestPoint(sshSidebarTestHit(t, d, "ssh-host", "h1").rect)
	d.app.ssh.hostSel = 1
	if !d.openSSHHostContextMenu(row.X, row.Y) || !d.explorerMenu.open || d.app.ssh.hostSel != 0 {
		t.Fatal("right-click failed to select the host and open the shared popup")
	}
	checkMenu := func() {
		if d.explorerMenu.header != "worker · SSH (密码)" {
			t.Fatalf("wrong menu header: %q", d.explorerMenu.header)
		}
		want := []string{"连接", "连接终端", "新建会话", "测试连接", "编辑主机...", "复制 SSH 命令", "会话与工具", "SFTP 文件传输", "复制主机配置", "查看主机指纹", "管理", "移动到分组", "新建主机...", "断开全部会话", "危险操作", "删除主机..."}
		var got []string
		for _, item := range d.explorerMenu.items {
			if item.sep {
				continue
			}
			got = append(got, item.label)
			if item.kind == "delete" && !item.danger || item.kind == "connect" && item.shortcut != "Enter" {
				t.Fatalf("incorrect styling or shortcut: %+v", item)
			}
		}
		if !slices.Equal(want, got) {
			t.Fatalf("grouped items: %v", got)
		}
	}
	checkMenu()
	d.closeMenuPopup()
	clipboard, restore := captureClipboard(t)
	defer restore()
	more := sshSidebarTestHit(t, d, "ssh-host-more", "h1")
	d.dispatch(more.action)
	checkMenu()
	choose := func(kind string) {
		t.Helper()
		idx := slices.IndexFunc(d.explorerMenu.items, func(v explorerMenuEntry) bool { return v.kind == kind })
		if idx < 0 {
			t.Fatalf("missing menu item %s", kind)
		}
		d.explorerMenuDispatch(idx)
		pumpMessages()
	}
	choose("copy")
	if *clipboard != "ssh -p 22 root@10.0.0.1" {
		t.Fatalf("unexpected clipboard: %q", *clipboard)
	}
	paint()
	d.dispatch(more.action)
	choose("duplicate")
	dup := d.sshHostByID("worker 副本")
	if dup == nil || dup.credRef == string(originalRef) || dup.host != "10.0.0.1" {
		t.Fatalf("copy is missing or shares host credentials: %+v", dup)
	}
	duplicateRef := core.CredentialRef(dup.credRef)
	if fields, err := creds.Resolve(context.Background(), duplicateRef); err != nil || fields["password"] != "test" {
		t.Fatal("copied encrypted credential cannot be resolved")
	}
	d.refreshSSHHosts()
	if d.sshHostByID("worker 副本") == nil || d.sshHostByID("other").authKind != sshAuthKey || !d.sshHostConnected("h1") {
		t.Fatal("refresh lost the stored copy, key type or active terminal")
	}

	d.newSSHSession("h1")
	d.newSSHSession("other")
	paint()
	d.dispatch(sshSidebarTestHit(t, d, "ssh-host-more", "h1").action)
	choose("delete")
	if !d.confirm.open || d.confirm.kind != confirmDefaultCancel || d.confirm.keyboardOK {
		t.Fatal("delete confirmation did not default to Cancel")
	}
	wapi.SendMessageW(d.confirm.hwnd, wapi.WM_KEYDOWN, vkReturn, 0)
	if d.confirm.open || d.sshHostByID("h1") == nil {
		t.Fatal("default Enter did not cancel")
	}
	pumpMessages()
	paint()
	d.dispatch(sshSidebarTestHit(t, d, "ssh-host-more", "h1").action)
	choose("delete")
	// Confirm through the real custom button, with no preceding mousemove.
	button := sshSidebarTestPoint(d.confirm.okRect)
	wapi.SendMessageW(d.confirm.hwnd, wapi.WM_LBUTTONUP, 0, packPoint16(button))
	pumpMessages()
	if d.sshHostByID("h1") != nil || len(d.app.ssh.sessions) != 1 || d.app.ssh.activeSession().hostID != "other" {
		t.Fatal("delete did not remove exactly the configured host and its tabs")
	}
	if _, err := creds.Resolve(context.Background(), originalRef); !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("original credential was not removed: %v", err)
	}
	if _, err := creds.Resolve(context.Background(), duplicateRef); err != nil {
		t.Fatalf("copy credential was affected by deletion: %v", err)
	}
	d.refreshSSHHosts()
	if d.sshHostByID("h1") != nil {
		t.Fatal("deleted host returned after reload")
	}
	paint()
	blank := d.app.ssh.sidebar.view
	if !d.openSSHHostContextMenu(blank.Left+2, blank.Bottom-3) || len(d.explorerMenu.items) != 3 || !d.explorerMenu.items[2].disabled {
		t.Fatal("blank menu or disconnected state is wrong")
	}
}

func TestSSHSidebarEmptyAlignSnippetsAndWelcomeActions(t *testing.T) {
	d, _ := sshViewportNativeWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	d.liveDataDir = t.TempDir()
	d.closeSSHAllSessions()
	t.Cleanup(func() {
		d.closeModal()
		d.closeMenuPopup()
		d.closeConfirm()
		d.releaseEditBrush()
		d.releaseFieldBrush()
		pumpMessages()
	})
	paint := func() { d.hits.reset(); d.paintSSH(0, v5WorkArea(1280, 800)) }
	paint()
	title, _ := sshMainEmptyCopy(true)
	if title != "没有打开的终端会话" || len(sshEmptyShortcuts) != 4 || len(nightHits(d)["ssh-host-new-top"]) != 0 || len(nightHits(d)["ssh-recent"]) != 0 {
		t.Fatal("invalid empty workspace hierarchy")
	}
	sshSidebarTestHit(t, d, "ssh-host-open", "h1")
	sshSidebarTestHit(t, d, "ssh-host-empty-new", "")
	if !d.sshSidebarKey('N', true, false, false) || !d.modal.open || d.modal.kind != modalSSHHost {
		t.Fatal("Ctrl+N failed to open new-host modal")
	}
	d.closeModal()
	if !d.sshSidebarKey('B', true, false, false) || !d.explorerCollapsed || wapi.IsWindowVisible(d.sidebarFilter.sshHwnd) {
		t.Fatal("Ctrl+B failed to hide the sidebar and EDIT")
	}
	if !d.sshSidebarKey('B', true, false, false) || d.explorerCollapsed {
		t.Fatal("Ctrl+B failed to restore the sidebar")
	}
	if !d.onKeyDown(vkReturn) || d.app.ssh.activeSession().status != sshAwaitTrust {
		t.Fatal("Enter did not start the selected SSH host")
	}
	d.app.ssh.prompt = hostKeyPrompt{}
	d.closeSSHAllSessions()
	d.dispatch(act("ssh-sidebar-tab", "", sshSidebarSnippets))
	d.dispatch(act("ssh-snippet-new", "", 0))
	if !d.modal.open || d.modal.kind != modalSSHSnippet || d.modal.winuiWin == nil || d.modal.sshSnippetUI == nil {
		t.Fatal("snippet editor WinUI modal does not open")
	}
	mh := snapshotOwnedModal(t, d)
	nameH, _, cmdH := d.modal.sshSnippetUI.nativeEditHandles()
	if nameH == 0 || cmdH == 0 {
		t.Fatal("snippet editor native name/command edits missing")
	}
	for _, ch := range "Disk" {
		wapi.SendMessageW(nameH, wapi.WM_CHAR, uintptr(ch), 1)
	}
	for _, ch := range "df -h" {
		wapi.SendMessageW(cmdH, wapi.WM_CHAR, uintptr(ch), 1)
	}
	wapi.UpdateWindow(mh)
	clickOwnedModal(t, d, d.modal.sshSnippetUI.okR)
	if d.modal.open || len(d.app.ssh.sidebar.Snippets) != 1 {
		t.Fatal("new snippet was not saved")
	}
	item := d.app.ssh.sidebar.Snippets[0]
	if item.Name != "Disk" || item.Command != "df -h" {
		t.Fatalf("unexpected saved snippet %+v", item)
	}
	d.app.ssh.sidebar.Snippets = nil
	d.loadSSHSidebar()
	if !slices.Equal(d.app.ssh.sidebar.Snippets, []sshSnippet{item}) {
		t.Fatal("snippet was not restored from storage")
	}
	clipboard, restore := captureClipboard(t)
	defer restore()
	paint()
	hit := sshSidebarTestHit(t, d, "ssh-snippet", item.ID)
	d.dispatch(hit.action)
	if *clipboard != "df -h" {
		t.Fatal("snippet did not use clipboard with no active terminal")
	}
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	var writes []string
	old := sshTestWriteHook
	sshTestWriteHook = func(b []byte) bool { writes = append(writes, string(b)); return true }
	t.Cleanup(func() { sshTestWriteHook = old })
	paint()
	sshSidebarTestHit(t, d, "ssh-host-new-top", "")
	sshSidebarTestHit(t, d, "ssh-sess-close", "")
	hit = sshSidebarTestHit(t, d, "ssh-snippet", item.ID)
	d.dispatch(hit.action)
	pt := sshSidebarTestPoint(hit.rect)
	if !d.onSSHHostDoubleClick(pt.X, pt.Y) || !slices.Equal(writes, []string{"df -h"}) {
		t.Fatalf("double click sent a duplicate or changed the input: %q", writes)
	}
	if !d.sshHandleTermKey('C', true, false, false) || !slices.Equal(writes, []string{"df -h", "\x03"}) {
		t.Fatal("Ctrl+C did not interrupt the connected terminal")
	}
	if !d.openSSHHostContextMenu(pt.X, pt.Y) || !d.explorerMenu.open {
		t.Fatal("missing snippet context menu")
	}
	deleteIndex := slices.IndexFunc(d.explorerMenu.items, func(e explorerMenuEntry) bool { return e.kind == "delete" })
	d.explorerMenuDispatch(deleteIndex)
	pumpMessages()
	if !d.confirm.open {
		t.Fatal("snippet delete did not ask for confirmation")
	}
	d.confirmAccepted()
	pumpMessages()
	d.loadSSHSidebar()
	if len(d.app.ssh.sidebar.Snippets) != 0 {
		t.Fatal("snippet delete was not persisted")
	}
	d.sshConnectionReady(sess, *d.sshHostByID("h1"))
	d.dispatch(act("ssh-sidebar-tab", "", sshSidebarHistory))
	paint()
	historyPoint := sshSidebarTestPoint(sshSidebarTestHit(t, d, "ssh-history", "h1").rect)
	if !d.openSSHHostContextMenu(historyPoint.X, historyPoint.Y) || len(d.explorerMenu.items) != 1 ||
		d.explorerMenu.items[0].kind != "clear" || d.explorerMenu.items[0].disabled {
		t.Fatal("history context menu must allow clearing nonempty history")
	}
	d.explorerMenuDispatch(0)
	pumpMessages()
	if !d.confirm.open {
		t.Fatal("clearing history did not ask for confirmation")
	}
	d.confirmAccepted()
	pumpMessages()
	d.loadSSHSidebar()
	if len(d.app.ssh.sidebar.History) != 0 || d.app.ssh.activeSession() != sess {
		t.Fatal("clearing history was not persisted or affected the active session")
	}
}

func TestSSHSidebarEmptyAlignHistoryRealConnection(t *testing.T) {
	server := fxtest.NewSSHServer(t, "ops", "secret")
	d, bridge, _ := newSSHLiveWindow(t, server)
	t.Cleanup(bridge.close)
	d.hwnd = 0
	d.app.module = moduleSSH
	nightResetSSH(d)
	fxtest.ConfirmServer(t, bridge.trust, server)
	addr, port := server.HostPort()
	for _, id := range []string{"first", "second"} {
		d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{id: id, name: id, host: addr, port: itoa(port), user: "ops", credRef: "cred://ssh/test"})
		d.sshOpenHostSession(id)
		current := d.app.ssh.activeSession()
		if !drainUntil(t, d, func() bool { return current.status == sshConnected }, 5*time.Second) {
			t.Fatalf("loopback host %s failed to connect", id)
		}
	}
	d.app.ssh.sidebar.History = nil
	d.loadSSHSidebar()
	history := d.app.ssh.sidebar.History
	if len(history) != 2 || history[0].HostID != "second" || history[1].HostID != "first" || history[0].ConnectedAt.Before(history[1].ConnectedAt) {
		t.Fatalf("wrong persisted connection order: %+v", history)
	}
	d.closeSSHAllSessions()
	d.sshSelectSidebar(sshSidebarHistory)
	d.hits.reset()
	d.paintSSH(0, v5WorkArea(1280, 800))
	hit := sshSidebarTestHit(t, d, "ssh-history", "first")
	d.dispatch(hit.action)
	if len(d.app.ssh.sessions) != 0 {
		t.Fatal("single history click opened a connection")
	}
	pt := sshSidebarTestPoint(hit.rect)
	if !d.onSSHHostDoubleClick(pt.X, pt.Y) || d.app.ssh.activeSession().hostID != "first" {
		t.Fatal("history double click did not open its host")
	}
	d.closeSSHAllSessions()
	d.hits.reset()
	d.paintSSH(0, v5WorkArea(1280, 800))
	d.dispatch(sshSidebarTestHit(t, d, "ssh-recent", "second").action)
	if len(d.app.ssh.sessions) != 1 || d.app.ssh.activeSession().hostID != "second" {
		t.Fatal("single recent click did not open its host")
	}
	d.closeSSHAllSessions()
}

func TestSSHSidebarEmptyAlignGDINoGrowth(t *testing.T) {
	d, _ := sshViewportNativeWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	d.closeSSHAllSessions()
	area := v5WorkArea(1280, 800)
	buf, _, ok := newIconBitmap(0, area.Right)
	if !ok {
		t.Fatal("allocate GDI stress bitmap")
	}
	defer buf.release()
	run := func() {
		for _, dark := range []bool{false, true} {
			d.ApplyThemeAtomic(ThemeMode(dark))
			for i := sshSidebarHosts; i <= sshSidebarHistory; i++ {
				d.sshSelectSidebar(i)
				d.hits.reset()
				d.paintSSH(buf.dc, area)
			}
			d.sshSelectSidebar(sshSidebarHosts)
			d.hits.reset()
			d.paintSSH(buf.dc, area)
			d.dispatch(sshSidebarTestHit(t, d, "ssh-host-more", "h1").action)
			if !d.explorerMenu.open {
				t.Fatal("GDI cycle did not open the group menu")
			}
			d.closeMenuPopup()
			d.newSSHSession("h1")
			d.hits.reset()
			d.paintSSH(buf.dc, area)
			d.closeSSHAllSessions()
			pumpMessages()
			d.painter.releaseIconBitmaps()
			flushIconGDI.Call()
		}
	}
	run()
	runtime.GC()
	before := gdiHandleCount()
	if before <= 0 {
		t.Fatal("GetGuiResources returned no handles")
	}
	for range 10 {
		run()
	}
	after := gdiHandleCount()
	t.Logf("GR_GDIOBJECTS before=%d after=%d delta=%d", before, after, after-before)
	if after > before {
		t.Fatalf("GDI objects grew by %d", after-before)
	}
}
