package main

import "testing"

func TestWorkbenchPaste(t *testing.T) {
	old := clipboardTextReader
	defer func() { clipboardTextReader = old }()
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://x/end"
	a.urlCaret = 10
	a.body = ""
	a.headers = []apiHeader{{}, {}}
	a.sidebarSearch = ""
	d.textTargetKind = "api-sidebar-search"
	paste := func(kind string, n int, text string) {
		t.Helper()
		d.hits.reset()
		d.hits.addFocus(box(0, 0, 10, 10), act(kind, "", n), kind)
		d.focusIndex = 0
		reads := 0
		clipboardTextReader = func(uintptr) string { reads++; return text }
		if !d.onChar(0x16) || reads != 1 {
			t.Fatalf("%s paste reads=%d", kind, reads)
		}
	}
	paste("api-url", 0, " 订单😀/\r\n")
	if a.url != "https://x/订单😀/end" || a.urlCaret != 14 || a.sidebarSearch != "" || a.pending {
		t.Fatal(a.url, a.urlCaret)
	}
	paste("api-hkey", 1, "Content-Type")
	paste("api-hval", 1, "application/json")
	paste("api-hval", 1, "bad\r\nX: no")
	if a.headers[1].key != "Content-Type" || a.headers[1].value != "application/json" || a.headers[0].key != "" {
		t.Fatal(a.headers)
	}
	a.url = "/?a=1&b=#frag"
	paste("api-pkey", 1, "2")
	paste("api-pval", 1, "你&= 好")
	if r := apiParseParams(a.url); len(r) != 2 || r[1].key != "b2" || r[1].value != "你&= 好" {
		t.Fatal(a.url)
	}
	paste("api-body", 0, "{\r\n\t\"x\":1\r\n}")
	if a.body != "{\n\t\"x\":1\n}" {
		t.Fatal(a.body)
	}
	paste("api-resp-find", 0, "订单")
	if a.respFindQuery != "订单" {
		t.Fatal(a.respFindQuery)
	}
	paste("api-sidebar-search", 0, "测试")
	if a.sidebarSearch != "测试" {
		t.Fatal(a.sidebarSearch)
	}
	a.authModal, a.authStyle, a.authField = true, "basic", 1
	paste("api-url", 0, "test-only")
	if a.authDraftKey != "test-only" {
		t.Fatal("auth paste missed draft")
	}
	a.authModal = false
	clipboardTextReader = func(uintptr) string { t.Fatal("unexpected clipboard access"); return "" }
	d.modal.open = true
	d.onChar(0x16)
	d.modal.open = false
	d.ime.active = true
	d.onChar(0x16)
	d.ime.active = false
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 10, 10), act("api-send", "", 0), "send")
	d.onChar(0x16)
}

func TestPasteAfterClickingEmptyAPIAddress(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	dc, release := v8MemoryDC(t)
	defer release()
	d.app.api.url = ""
	d.textTargetKind = "api-sidebar-search"
	area := box(0, 0, 900, 620)
	d.paintAPIRequest(dc, area)
	d.paintAPIAddressBar(dc, d.apiRow2RectOf(area))
	g := d.apiURL.rect
	d.onMouseUp(uintptr(uint16(g.Left+1)) | uintptr(uint16((g.Top+g.Bottom)/2))<<16)
	old := clipboardTextReader
	defer func() { clipboardTextReader = old }()
	const url = "https://example.invalid/测试?x=1&y=2"
	clipboardTextReader = func(uintptr) string { return url }
	if !d.onChar(0x16) || d.app.api.url != url || d.app.api.sidebarSearch != "" || d.app.api.pending {
		t.Fatal("paste missed address or triggered send")
	}
}

func TestPasteOtherCustomSearchFields(t *testing.T) {
	old := clipboardTextReader
	defer func() { clipboardTextReader = old }()
	clipboardTextReader = func(uintptr) string { return "keyword" }
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	for _, tc := range []struct {
		m     module
		kind  string
		value *string
	}{
		{moduleAssets, "inv-search", &d.app.inventory.search},
		{moduleAudit, "audit-search", &d.app.audit.search},
		{moduleTrace, "trace-search", &d.app.trace.search},
	} {
		d.app.module = tc.m
		d.hits.reset()
		d.hits.addFocus(box(0, 0, 100, 20), act(tc.kind, "", 0), tc.kind)
		d.focusIndex = 0
		if !d.onChar(0x16) || *tc.value != "keyword" {
			t.Fatal(tc.kind)
		}
	}
}
