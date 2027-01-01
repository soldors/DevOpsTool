package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/assets"
)

func TestAssetPermissionPersistReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	store, err := assets.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		policy ReadOnlyPolicy
		label  string
	}{{ReadOnlyDefaultWritable, "直接可写"}, {ReadOnlyDefaultReadOnly, "确认可写"}, {ReadOnlyForceLocked, "只读"}}
	for i, tc := range cases {
		cd := connDialogState{id: core.NewAssetID(), name: tc.label, host: "localhost", port: "5432", driver: "PostgreSQL", db: "postgres", ref: "fixture", readOnly: i > 0, readOnlyLocked: i == 2}
		rec, _, err := cd.connectionInput()
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Save(rec); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := assets.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.live = &liveWorkbench{assets: reopened}
	d.reloadLiveAssets()
	if len(d.app.assets) != 3 {
		t.Fatal(d.app.assets)
	}
	for _, a := range d.app.assets {
		if assetPermission(a) != a.name {
			t.Fatal(a)
		}
		for _, tc := range cases {
			if a.name == tc.label && a.policy != tc.policy {
				t.Fatal(a)
			}
		}
		if a.policy == ReadOnlyForceLocked {
			s := &session{assetID: a.id, readOnlyOverride: true}
			d.app.settings.ReadOnlyPolicy = ReadOnlyProtectionOff
			if target, ok := d.liveSQLTarget(s); !ok || !target.ReadOnly {
				t.Fatal("locked target became writable")
			}
		}
	}
}

func TestAssetMenuStatusAndCopy(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	var got string
	clipboardWriter = func(_ uintptr, v string) bool { got = v; return true }
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{true, false} {
			d := uiGateWindow(dpi, dark)
			d.app.module = moduleAssets
			d.app.assets = assetsLayoutSamples()
			d.sharedHealth()["orders"] = explorerHealth{ok: true, identity: d.connectionIdentity("orders")}
			area := box(0, 0, d.px(1440), d.px(1100))
			d.paintAssets(0, area)
			for _, a := range d.app.assets {
				more, ok := assetsVisualHit(d, "asset-more", a.id)
				if !ok {
					t.Fatal(a.id)
				}
				d.assetsMenu(a.id)
				m := d.explorerMenu
				var keys []string
				for _, it := range m.items {
					if !it.sep {
						keys = append(keys, it.kind)
					}
				}
				want := "details copy clone delete"
				if a.kind != moduleAPI {
					want = "test " + want
				}
				if m.header != "" || strings.Join(keys, " ") != want || !m.items[len(m.items)-1].danger {
					t.Fatalf("menu %v", keys)
				}
				r := fitDropdownMenu(more.rect, d.px(160), d.px(140), area, d.px(8), d.px(2))
				if r.Right != more.rect.Right || r.Top != more.rect.Bottom+d.px(2) {
					t.Fatal(r, more)
				}
				d.explorerMenuClose()
			}
			cp, _ := assetsVisualHit(d, "asset-copy", "orders")
			got = ""
			d.dispatch(cp.action)
			if got != "orders.db.example.org:5432" || d.app.module != moduleAssets {
				t.Fatal(got)
			}
			for _, v := range []struct {
				key   string
				count int
			}{{"online", 1}, {"online", 6}, {"offline", 5}, {"offline", 6}} {
				d.dispatch(act2("inv-status-pick", v.key, ""))
				if rows := d.assetRowsFiltered(); len(rows) != v.count {
					t.Fatal(v, rows)
				}
			}
			d.painter.release()
		}
	}
}

func TestAssetFormFirstFrameOrder(t *testing.T) {
	check := func(file string, parts ...string) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		rest := string(data)
		for _, part := range parts {
			i := strings.Index(rest, part)
			if i < 0 {
				t.Fatalf("%s missing or out of order: %s", file, part)
			}
			if strings.Contains(rest[:i], "showWindowNative.Call(backdrop, 4)") && file != "modal_windows.go" {
				t.Fatalf("early backdrop in %s", file)
			}
			rest = rest[i+len(part):]
		}
	}
	check("conn_dialog_modal_windows.go", "d.connBuildModalControls()", "d.connRelayoutModalEdits()", "d.showAssetFormFirstFrame(")
	// P30：SSH 主机弹窗已迁 WinUI owned 视图（openWinUIModal），不再走
	// showAssetFormFirstFrame 原生首帧管线；其打开/关闭原子性由
	// modal_sync_flicker 与 TestP30 真实窗口断言覆盖。
	check("modal_windows.go", "func (d *nativeWindow) showAssetFormFirstFrame(", "popupRenderOffscreen(hwnd, w, h, d.paintModal)", "procBeginDeferWindowPos.Call(2)", "procDeferWindowPos.Call(batch, hwnd", "procDeferWindowPos.Call(batch, backdrop", "procEndDeferWindowPos.Call(batch)", "procRedrawWindow.Call")
}

func TestAssetConnectionFeedbackWidth(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := uiGateWindow(dpi, false)
		defer p17ReleaseWindowGDI(d, d.painter)
		dc := testOffscreenSurface(t, d.px(650)).dc
		test, cancel := box(0, 0, d.px(96), d.px(32)), box(d.px(330), 0, d.px(80), d.px(32))
		area := d.connectionFeedbackRect(test, cancel)
		fits := func(v string) bool { return textWidth(dc, d.painter.status, v) <= area.Right-area.Left }
		for _, full := range []string{"连接成功: SQL Server 微软 (10724.20.1 Enterprise Edition) · 123 ms · 目录可读", "连接成功 · SQL Server (Microsoft SQL Server 2022) · 123 ms · 目录可读"} {
			short := connectionSuccessSummary(full, fits)
			if !fits(short) || !strings.Contains(short, "123 ms") || !strings.Contains(short, "目录可读") || area.Right >= cancel.Left {
				t.Fatalf("%d %q", dpi, short)
			}
			d.paintConnectionFeedback(dc, test, cancel, full)
			if d.modal.feedbackRect != area || connectionSuccessSummary(full, func(string) bool { return true }) != full {
				t.Fatal("lost full feedback")
			}
		}
	}
}

func TestAssetAPIOriginAndProbeIdentity(t *testing.T) {
	origin, methods := assetAPIInfo(apiCollection{reqs: []apiRequestSpec{{url: "https://user:password@example.org:8080/p?token=secret", method: "get"}, {method: "GET"}}})
	if origin != "https://example.org:8080" || methods != "GET ×2" {
		t.Fatal(origin, methods)
	}
	d, a := connectedEmptyAsset(t)
	d.disconnectAssetHealth(a.id)
	d.app.inventory.tests = map[string]assetProbe{a.id: {testID: "probe", identity: d.connectionIdentity(a.id)}}
	done := core.Event{ID: "probe", State: string(core.TestSucceeded)}
	if !d.finishAssetTest(done) || !d.assetConnected(*a) || d.assetTesting(a.id) {
		t.Fatal("probe did not update shared health")
	}
	d.app.inventory.tests[a.id] = assetProbe{testID: "probe", identity: d.connectionIdentity(a.id)}
	a.db = "changed"
	if !d.finishAssetTest(done) || d.assetConnected(*a) {
		t.Fatal("stale probe reconnected different target")
	}
}
