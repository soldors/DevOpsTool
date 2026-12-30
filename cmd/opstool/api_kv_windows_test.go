package main

import "testing"

func TestAPIKeyValueEmptyRows(t *testing.T) {
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleAPI
	a := &d.app.api
	const base = "https://example.test/item#fragment"
	a.url = base
	a.headers = nil
	focus := func(tab int, kind string) {
		t.Helper()
		a.tab = tab
		d.hits.reset()
		d.paintAPIRequest(0, v5WorkArea(1000, 720))
		focusV6Action(t, d, kind, 0)
		d.dispatch(act(kind, "", 0))
	}
	focus(0, "api-pval")
	if a.url != base || a.editField != "pval" {
		t.Fatal("virtual parameter changed URL or lost focus")
	}
	if !d.applyTextToFocus("中文") {
		t.Fatal("value first")
	}
	focus(0, "api-pkey")
	d.applyTextToFocus("q")
	rows := apiParseParams(a.url)
	if len(rows) != 1 || rows[0].key != "q" || rows[0].value != "中文" {
		t.Fatal(a.url)
	}
	original := a.url
	focus(0, "api-ptoggle")
	if a.url != base {
		t.Fatal(a.url)
	}
	focus(0, "api-ptoggle")
	if a.url != original {
		t.Fatal(a.url)
	}
	focus(0, "api-pdel")
	focus(0, "api-pkey")
	d.applyTextToFocus("x")
	d.applyBackspaceToFocus()
	if a.url != base {
		t.Fatal(a.url)
	}
	focus(1, "api-hkey")
	if len(a.headers) != 0 {
		t.Fatal("focus created header")
	}
	d.applyTextToFocus("X-Test")
	focus(1, "api-hval")
	d.applyTextToFocus("abc")
	if len(a.headers) != 1 || a.headers[0].value != "abc" || a.headers[0].key != "X-Test" {
		t.Fatal(a.headers)
	}
	focus(1, "api-hdel")
	focus(1, "api-hval")
	d.applyTextToFocus("x")
	d.applyBackspaceToFocus()
	if len(a.headers) != 0 {
		t.Fatal("empty header kept")
	}
	if !d.apiFieldControl(26) || len(a.headers) != 1 || a.headers[0].value != "x" {
		t.Fatal("undo failed")
	}
}
