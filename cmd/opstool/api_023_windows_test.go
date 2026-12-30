package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPI023BatchLocalRejections(t *testing.T) {
	d := apiBatchWindow(t)
	a := &d.app.api
	a.url = ""
	for i := range a.collections {
		for j := range a.collections[i].reqs {
			a.collections[i].reqs[j].url = " "
		}
	}
	d.startAPIBatch("c1")
	if a.pending || a.batch.active || !strings.Contains(d.app.toast, "失败 3") {
		t.Fatal(d.app.toast)
	}
}

func TestAPI023BatchTerminal(t *testing.T) {
	for _, mode := range []string{"mock", "liveSwitch", "cancel", "emptySnapshot"} {
		t.Run(mode, func(t *testing.T) {
			d := apiBatchWindow(t)
			a := &d.app.api
			a.pending = true
			a.activeSendID = 7
			a.sendViewID = a.viewID
			a.batch = apiBatchState{active: true, order: []apiBatchItem{{reqID: "r1"}}}
			a.activeRequestSpec().asserts = []apiAssert{{Kind: apiAssertStatus, Value: "201"}}
			a.sendAsserts = d.freezeAssertionsForSend()
			a.activeRequestSpec().asserts[0].Value = "200"
			if mode == "liveSwitch" {
				a.viewID++
				d.onLiveAPIResult(7, nil, nil)
			} else {
				if mode == "cancel" {
					a.batch.cancel = true
				}
				if mode == "emptySnapshot" {
					a.sendAsserts = nil
					a.activeRequestSpec().asserts[0].Value = "403"
				}
				d.onAPIEvent(apiEvent{kind: apiEvtDone, resp: &apiResponse{code: 200}}, 7)
			}
			if a.pending || a.batch.active {
				t.Fatal("stuck")
			}
			want := map[string]string{"mock": "失败 1", "liveSwitch": "请求已切换", "cancel": "已取消", "emptySnapshot": "成功 1"}[mode]
			if !strings.Contains(d.app.toast, want) {
				t.Fatal(d.app.toast)
			}
			if mode == "mock" && apiAssertSummary(a.response) != "断言 0/1 通过" {
				t.Fatal("lost assertion snapshot")
			}
		})
	}
}

func TestAPI023DraftBodyType(t *testing.T) {
	d := apiBatchWindow(t)
	a := &d.app.api
	a.bodyType = apiBodyRaw
	a.collections[0].reqs[1].bodyType = apiBodyJSON
	d.selectAPIRequest("c1", "r2")
	if a.bodyType != apiBodyJSON {
		t.Fatal(a.bodyType)
	}
	d.selectAPIRequest("c1", "r1")
	if a.bodyType != apiBodyRaw {
		t.Fatal(a.bodyType)
	}
	d.saveAPIRequest()
	if a.activeRequestSpec().bodyType != apiBodyRaw {
		t.Fatal("lost body type")
	}
}

func TestAPI023TruncatedExport(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	p := filepath.Join(t.TempDir(), "body.txt")
	if err := os.WriteFile(p, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	r := &apiResponse{body: "partial", truncate: true}
	d.app.api.response = r
	if d.exportAPIResponseBody(p) == nil {
		t.Fatal("silent truncation")
	}
	if data, err := os.ReadFile(p); err != nil || string(data) != "original" {
		t.Fatal("overwrote original")
	}
	if err := d.writeAPIResponse(p, r, true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(p); err != nil || string(data) != "partial" {
		t.Fatal("bad preview")
	}
}

func TestAPI023Fields(t *testing.T) {
	old := clipboardTextReader
	defer func() { clipboardTextReader = old }()
	clipboardTextReader = func(uintptr) string { return "new" }
	for _, kind := range []string{"api-url", "api-body", "api-hkey", "api-hval", "api-pkey", "api-pval", "api-sidebar-search", "api-resp-find"} {
		t.Run(kind, func(t *testing.T) {
			d := v8API()
			defer p17ReleaseWindowGDI(d, d.painter)
			a := &d.app.api
			a.headers = []apiHeader{{key: "old", value: "old"}}
			a.body = "old"
			a.url = "https://x?old=old#f"
			a.sidebarSearch = "old"
			a.respFindQuery = "old"
			d.hits.reset()
			d.hits.addFocus(box(0, 0, 10, 10), act(kind, "", 0), kind)
			d.focusIndex = 0
			v, _ := a.inputValue(d.inputTarget())
			before := *v
			if !d.onChar(1) || !d.onChar(22) {
				t.Fatal("shortcut")
			}
			want := "new"
			if kind == "api-pkey" {
				want = "https://x?new=old#f"
			}
			if kind == "api-pval" {
				want = "https://x?old=new#f"
			}
			if *v != want {
				t.Fatal(*v)
			}
			if !d.onChar(26) || *v != before {
				t.Fatal("undo", *v)
			}
		})
	}
}

func TestAPI023CutCopy(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	copied := ""
	clipboardWriter = func(_ uintptr, s string) bool { copied = s; return true }
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://example.org?q=a%20b#fragment"
	a.headers = []apiHeader{{key: "Authorization", value: "private"}}
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 10, 10), act("api-pval", "", 0), "")
	d.hits.addFocus(box(0, 10, 10, 10), act("api-hval", "", 0), "")
	d.focusIndex = 0
	d.onChar(1)
	d.onChar(24)
	if copied != "a b" || a.url != "https://example.org?q=#fragment" {
		t.Fatal(copied, a.url)
	}
	d.onChar(26)
	if a.url != "https://example.org?q=a%20b#fragment" {
		t.Fatal(a.url)
	}
	d.focusIndex = 1
	d.onChar(1)
	d.onChar(3)
	d.onChar(24)
	if copied != "a b" || a.headers[0].value != "private" {
		t.Fatal("protected field copied or cut")
	}
}

func TestAPI023NoCrossModuleInput(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.api.url = "unchanged"
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 10, 10), act("api-url", "", 0), "")
	d.focusIndex = 0
	d.app.module = moduleSQL
	d.applyTextToFocus("中文路径")
	if d.app.api.url != "unchanged" {
		t.Fatal("stale focus wrote into API")
	}
}
