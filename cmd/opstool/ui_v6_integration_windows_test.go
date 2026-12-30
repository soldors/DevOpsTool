package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/editor"
)

func focusV6Action(t *testing.T, d *nativeWindow, kind string, index int) {
	t.Helper()
	for i := 0; i < d.hits.focusCount(); i++ {
		hit, _ := d.hits.focusRect(i)
		if hit.action.kind == kind && hit.action.n == index {
			d.focusIndex = i
			return
		}
	}
	t.Fatalf("missing focus action %s at %d", kind, index)
}

func TestV6SQLInputRoutesKeepBrowseAndExecutionSeparate(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	s := d.app.currentSession()
	s.browse = "orders-prod"
	s.text = "SELECT 'K值'; SELECT 'k值';"
	rect := wapi.RECT{Right: 800, Bottom: 600}

	d.paintFrame(0, rect, false)
	focusV6Action(t, d, "sql-obj-search", 0)
	if !d.applyTextToFocus("customers") {
		t.Fatal("object search did not accept text")
	}
	d.paintFrame(0, rect, false)
	if hits := nightHits(d)["object"]; len(hits) != 1 || hits[0] != "sales.customers" {
		t.Fatalf("object match hidden by parent filter: %+v", hits)
	}
	focusV6Action(t, d, "sql-obj-search-clear", 0)
	d.onKeyDown(vkReturn)

	focusV6Action(t, d, "conn-open", 0)
	d.onKeyDown(vkReturn)
	if !d.toolPopup.open {
		t.Fatal("连接选择悬浮弹窗未打开")
	}
	if d.layout.editor.Top != d.computeLayout(rect).editor.Top {
		t.Fatal("连接弹窗改变了编辑器布局")
	}
	// 悬浮弹窗不参与布局：直接选择第二项验证联动。
	if len(d.toolPopup.items) < 2 {
		t.Skip("连接数量不足")
	}
	d.toolPopupChoose(1)
	if s.assetID != s.browse {
		t.Fatalf("连接切换未同步目标与浏览：target=%s browse=%s", s.assetID, s.browse)
	}

	if !d.shortcut(editor.Find) {
		t.Fatal("native editor find shortcut ignored")
	}
	d.paintFrame(0, rect, false)
	// 新契约：查找条悬浮在编辑器右上角内侧，不改变编辑器 Top/Height。
	fb, ed := d.layout.findBar, d.layout.editor
	if fb.Top < ed.Top || fb.Right > ed.Right || fb.Bottom > ed.Bottom || !d.applyTextToFocus("k值") {
		t.Fatalf("find bar should float inside editor top-right: bar=%+v editor=%+v", fb, ed)
	}
	if len(d.find.matches) != 2 || s.text[d.find.matches[0][0]:d.find.matches[0][1]] != "K值" {
		t.Fatalf("incorrect UTF-8 spans: %v", d.find.matches)
	}
	d.onKeyDown(vkReturn)
	if d.sqlFindStatus() != "2/2" || !d.onKeyDown(vkEscape) || d.find.open {
		t.Fatal("find navigation or escape failed")
	}
}

func TestV6APIRequestActionsPreserveFragmentsAndVariables(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.url = "https://local.invalid/path?q={{term}}&tag=a%20b&tag=two&flag#section?old"
	r := v5WorkArea(1000, 720)
	d.paintAPIRequest(0, r)
	focusV6Action(t, d, "api-pval", 2)
	if !d.applyTextToFocus(" 二") || !d.applyBackspaceToFocus() {
		t.Fatal("parameter edit from keyboard focus failed")
	}
	if a.url != "https://local.invalid/path?q={{term}}&tag=a%20b&tag=two+&flag#section?old" {
		t.Fatalf("parameter changed the rest of the URL: %s", a.url)
	}
	focusV6Action(t, d, "api-pdel", 1)
	if !d.onKeyDown(vkReturn) || len(apiParseParams(a.url)) != 3 {
		t.Fatal("delete parameter not wired")
	}
	focusV6Action(t, d, "api-padd", 0)
	if !d.onKeyDown(vkReturn) {
		t.Fatal("add parameter not wired")
	}
	d.paintFrame(0, wapi.RECT{Right: 1280, Bottom: 720}, false)
	hit, ok := d.hits.focusRect(d.focusIndex)
	if !ok || hit.action.kind != "api-pkey" || hit.action.n != 3 {
		t.Fatalf("new parameter key was not focused: %+v", hit)
	}
	a.tab = 1
	a.headers = []apiHeader{{key: "X-Test", value: "one"}}
	d.hits.reset()
	d.paintAPIRequest(0, r)
	focusV6Action(t, d, "api-hdel", 0)
	if !d.onKeyDown(vkReturn) || len(a.headers) != 0 {
		t.Fatal("delete header not wired")
	}
}

func TestV6HistoryPageShowsEveryRecordAndOpensPaintedRow(t *testing.T) {
	for _, mod := range []module{moduleTrace, moduleAudit} {
		t.Run(fmt.Sprint(mod), func(t *testing.T) {
			d := nightPaintWindow()
			defer p17ReleaseWindowGDI(d, d.painter)
			d.app.module = mod
			d.app.history = nil
			for i := 0; i < 40; i++ {
				d.app.history = append(d.app.history, historyEntry{title: fmt.Sprintf("Row %d", i), module: "SQL"})
			}
			r := wapi.RECT{Right: 800, Bottom: 600}
			rowKind, nextKind := "trace-row", "trace-page-next"
			if mod == moduleAudit {
				rowKind, nextKind = "histrow", "audit-page-next"
			}
			seen := make(map[string]bool)
			for page := 0; page < 40; page++ {
				d.paintFrame(0, r, false)
				rows := d.app.trace.paintedRows
				if mod == moduleAudit {
					rows = d.app.audit.paintedRows
				}
				if hits := len(nightHits(d)[rowKind]); hits != len(rows) {
					t.Fatalf("page %d: %d hits for %d records", page, hits, len(rows))
				}
				for _, row := range rows {
					if seen[row.title] {
						t.Fatalf("duplicate row across pages: %s", row.title)
					}
					seen[row.title] = true
				}
				if len(nightHits(d)[nextKind]) == 0 {
					break
				}
				focusV6Action(t, d, nextKind, 0)
				if !d.onKeyDown(vkReturn) {
					t.Fatal("could not turn page")
				}
			}
			if len(seen) != len(d.app.history) {
				t.Fatalf("only %d of %d rows reached", len(seen), len(d.app.history))
			}
			focusV6Action(t, d, rowKind, 0)
			if !d.onKeyDown(vkReturn) {
				t.Fatal("keyboard could not open record")
			}
			d.paintFrame(0, r, false)
			if mod == moduleAudit {
				a := &d.app.audit
				if !a.detailOpen || len(a.paintedRows) == 0 || len(nightHits(d)[rowKind]) != len(a.paintedRows) {
					t.Fatal("bottom detail must preserve visible rows")
				}
				for _, hit := range d.hits.regions {
					if hit.action.kind == rowKind && hit.rect.Bottom > a.detailRect.Top {
						t.Fatal("row under audit detail")
					}
				}
				if !d.onKeyDown(vkEscape) || a.detailOpen {
					t.Fatal("Escape did not close audit detail")
				}
			} else if len(nightHits(d)[rowKind]) != 0 || !d.onKeyDown(vkEscape) {
				t.Fatal("compact detail has hidden list hits or does not close")
			}
		})
	}
}

func TestV6DemoConnectionSaveValidatesAndKeepsUniqueIDs(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	n := len(d.app.assets)
	conn := &connDialogState{name: "重名连接", host: "localhost", port: "65536", cred: "demo", db: "demo"}
	d.conn = conn
	d.dispatchPopup(act("conn-save", "", 0))
	if len(d.app.assets) != n || !strings.Contains(conn.tested, "1-65535") {
		t.Fatal("invalid port did not block demo save")
	}
	conn.port = "5432"
	for i := 0; i < 2; i++ {
		d.conn = conn
		d.dispatchPopup(act("conn-save", "", 0))
	}
	if len(d.app.assets) != n+2 || d.app.assets[n].id == d.app.assets[n+1].id {
		t.Fatal("same-name connection IDs collided")
	}
}
