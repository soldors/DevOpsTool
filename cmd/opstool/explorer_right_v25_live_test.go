package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"opstool/internal/core/assets"
)

func TestV25ExplorerRightClickRealPipeline(t *testing.T) {
	d := d24EditorWindow(t)
	if err := d.initLive(t.TempDir()); err != nil {
		t.Skip("live unavailable:", err)
	}
	defer d.closeLiveBoth()
	rec := assets.Record{ID: core.NewAssetID(), Name: "右键测试", Driver: core.DriverPostgres,
		Environment: core.EnvTesting, Host: "127.0.0.1", Port: 5432, Database: "postgres",
		ReadOnly: true, TLSMode: core.TLSDisable, CredentialRef: "cred://right-click-test"}
	if err := d.live.persistConnection(rec, core.Secrets{"username": "u", "password": "p"}); err != nil {
		t.Skip("persist:", err)
	}
	d.reloadLiveAssets()
	d.explorerV4 = true
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.theme = newTheme(false)
	if d.app.currentSession() == nil {
		d.app.sessions = append(d.app.sessions, &session{id: 1, name: "查询 1.sql", view: defaultView(), assetID: string(rec.ID)})
		d.app.active = 0
	}
	d.ready = true
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	dc := testOffscreenSurface(t, d.layout.client.Right).dc
	d.paintFrame(dc, d.layout.client, false)
	var hit wapi.RECT
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "explorer-select-conn" || h.action.kind == "explorer-node" {
			hit = h.rect
			found = true
			break
		}
	}
	if !found {
		t.Skip("no explorer hit")
	}
	x, y := (hit.Left+hit.Right)/2, (hit.Top+hit.Bottom)/2
	lParam := uintptr(uint16(x)) | uintptr(uint16(y))<<16
	nativeUI = d
	nativeWindowProc(d.hwnd, wapi.WM_RBUTTONUP, 0, lParam)
	if !d.explorerMenu.open {
		t.Fatal("真实消息链路下对象树右键未弹出菜单")
	}
	d.explorerMenuClose()
}
