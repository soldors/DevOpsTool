package main

// v10 结果表格：虚拟滚动 + 选区 + 智能复制。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func gridFixture(t *testing.T, rows, cols int) (*nativeWindow, *session) {
	t.Helper()
	d, s := v4TestSession()
	d.painter.release()
	d.painter = newNativePainter(96, newTheme(false))
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.theme = newTheme(false)
	res := &resultSnapshot{status: statusDone, eivedRows: rows}
	for c := 0; c < cols; c++ {
		res.columns = append(res.columns, column{key: string(rune('a'+c%26)) + string(rune('0'+c/26)), label: "col" + string(rune('0'+c)), typ: colText})
	}
	for r := 0; r < rows; r++ {
		row := cellRow{}
		for c := 0; c < cols; c++ {
			key := res.columns[c].key
			row[key] = "v" + string(rune('0'+r%10)) + "_" + key
		}
		res.rows = append(res.rows, row)
	}
	s.result = res
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1100), Bottom: d.px(800)})
	return d, s
}

func TestV10GridVirtualScrollbars(t *testing.T) {
	d, s := gridFixture(t, 300, 40)
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintResults(surface.dc, d.layout)
	if s.view.gridScrollYLimit <= 0 {
		t.Fatal("纵向滚动上限应大于 0")
	}
	if s.view.gridScrollLimit <= 0 {
		t.Fatal("横向滚动上限应大于 0")
	}
	kinds := map[string]bool{}
	for _, h := range d.hits.regions {
		kinds[h.action.kind] = true
	}
	if !kinds["grid-vscroll"] || !kinds["grid-hscroll"] {
		t.Fatalf("缺少滚动条命中: %+v", kinds)
	}
}

func captureClipboard(t *testing.T) (*string, func()) {
	t.Helper()
	prev := clipboardWriter
	var captured string
	clipboardWriter = func(owner uintptr, text string) bool {
		captured = text
		return true
	}
	return &captured, func() { clipboardWriter = prev }
}

func TestV10SmartCopy(t *testing.T) {
	d, s := gridFixture(t, 5, 3)
	out, restore := captureClipboard(t)
	defer restore()
	// 单元格：仅复制原始值。
	s.view.selMode = selCell
	s.view.selRow, s.view.selCol = 1, 2
	d.copySelection(s)
	if *out != "v1_"+s.result.columns[2].key {
		t.Fatalf("单元格复制=%q", *out)
	}
	// 整行：单行 TSV。
	s.view.selMode = selRow
	s.view.selRow = 2
	d.copySelection(s)
	lines := strings.Split(strings.TrimRight(*out, "\r\n"), "\r\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "\t") {
		t.Fatalf("整行复制=%q", *out)
	}
	// SQL IN。
	s.view.selMode = selRange
	s.view.selAnchorRow, s.view.selRow = 0, 4
	s.view.selAnchorCol, s.view.selCol = 1, 1
	d.copyAsSQLIn(s)
	if !strings.HasPrefix(*out, "(") || !strings.Contains(*out, "'") {
		t.Fatalf("SQL IN=%q", *out)
	}
}
