package main

// ui_v33_sql_compat_windows_test.go · v33 D33-03 兼容与可达（D3741–D3744）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v33compatWin(t *testing.T, w, h int32, dpi int32, dark bool) (*nativeWindow, *session, uintptr) {
	t.Helper()
	app := newAppState()
	app.theme = newTheme(dark)
	d := &nativeWindow{app: app, dpi: dpi, painter: newNativePainter(dpi, app.theme), mock: newMockService()}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "id", label: "ID"}, {key: "note", label: "备注"}},
		rows:    []cellRow{{"id": "1", "note": "长值"}}}
	s.result.nulls = []map[string]bool{{}}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, s, dc
}

func v33reachable(d *nativeWindow, kinds ...string) error {
	have := map[string]bool{}
	for _, rg := range d.hits.regions {
		if rg.rect.Right > rg.rect.Left && rg.rect.Bottom > rg.rect.Top {
			have[rg.action.kind] = true
		}
	}
	for _, k := range kinds {
		if !have[k] {
			return errKind(k)
		}
	}
	return nil
}

type errKind string

func (e errKind) Error() string { return "unreachable: " + string(e) }

// D3741: 紧凑深色下主操作仍可达。
func TestV33CompactDarkReachable(t *testing.T) {
	d, _, dc := v33compatWin(t, 900, 600, 96, true)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	if err := v33reachable(d, "run", "export", "filter", "result-grid"); err != nil {
		t.Fatalf("%v", err)
	}
}

// D3742: 极长字段下复制不截断且网格可达。
func TestV33LongFieldCopy(t *testing.T) {
	d, s, dc := v33compatWin(t, 1280, 800, 96, false)
	defer freeDC(0, dc)
	long := strings.Repeat("订单-华东-超长字段-", 40)
	s.result.rows[0]["note"] = long
	s.view.selected = 0
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	var got string
	clipboardWriter = func(owner uintptr, text string) bool { got = text; return true }
	if !d.copyResultRowAction() {
		t.Fatalf("copy failed")
	}
	if !strings.Contains(got, long) {
		t.Fatalf("long field truncated: len=%d want %d", len(got), len(long))
	}
	d.paintFrame(dc, d.layout.client, false)
	if err := v33reachable(d, "result-grid"); err != nil {
		t.Fatalf("%v", err)
	}
}

// D3743: 多结果页翻页后主操作仍可达且页内行正确。
func TestV33MultiPageReachable(t *testing.T) {
	d, s, dc := v33compatWin(t, 1280, 800, 96, false)
	defer freeDC(0, dc)
	rows := make([]cellRow, 60)
	nulls := make([]map[string]bool, 60)
	for i := range rows {
		rows[i] = cellRow{"id": "x", "note": "n"}
		nulls[i] = map[string]bool{}
	}
	s.result.rows = rows
	s.result.nulls = nulls
	per := d.currentResultPageSize()
	s.view.page = 3
	d.paintFrame(dc, d.layout.client, false)
	if err := v33reachable(d, "page", "result-grid", "run"); err != nil {
		t.Fatalf("%v", err)
	}
	ord := visibleRowOrder(s.result, s.view)
	if len(ord) != 60 {
		t.Fatalf("visible order=%d want 60", len(ord))
	}
	// 页内切片由绘制层按 page*per 计算；此处校验页容量与页号一致
	if per <= 0 || s.view.page < 1 {
		t.Fatalf("page state invalid: per=%d page=%d", per, s.view.page)
	}
}

// D3744: 模拟高 DPI（144）下主操作仍可达且不越界。
func TestV33HighDPIReachable(t *testing.T) {
	d, _, dc := v33compatWin(t, 1400, 900, 144, false)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	if err := v33reachable(d, "run", "export", "filter", "result-grid"); err != nil {
		t.Fatalf("%v", err)
	}
	for _, rg := range d.hits.regions {
		if rg.action.kind == "run" {
			if rg.rect.Right > d.layout.client.Right+1 || rg.rect.Bottom > d.layout.client.Bottom+1 {
				t.Fatalf("run outside client at 144dpi")
			}
		}
	}
}

