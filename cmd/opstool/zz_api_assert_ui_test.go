package main

// zz_api_assert_ui_test.go · 阶段三·3：断言解析、增删、持久化快照与评估。

import "testing"

func apiAssertWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求", method: "GET", url: "http://h/x"},
	}}}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	return d
}

func TestParseAPIAssertInput(t *testing.T) {
	cases := []struct {
		in   string
		ok   bool
		kind apiAssertKind
		key  string
		op   string
		val  string
	}{
		{"status||=|200", true, apiAssertStatus, "", "=", "200"},
		{"header|Content-Type|contains|json", true, apiAssertHeader, "Content-Type", "contains", "json"},
		{"json|data.id|=|7", true, apiAssertJSON, "data.id", "=", "7"},
		{"json|data.x|exists|", true, apiAssertJSON, "data.x", "exists", ""},
		{"bogus||=|1", false, "", "", "", ""},
		{"status||=|", false, "", "", "", ""}, // status 缺期望值
		{"json||=|1", false, "", "", "", ""},  // json 缺 key
	}
	for _, tc := range cases {
		a, ok := parseAPIAssertInput(tc.in)
		if ok != tc.ok {
			t.Fatalf("%q ok=%v want %v", tc.in, ok, tc.ok)
		}
		if ok && (a.Kind != tc.kind || a.Key != tc.key || a.Op != tc.op || a.Value != tc.val) {
			t.Fatalf("%q parsed=%+v", tc.in, a)
		}
	}
}

func TestAPIAssertAddDeleteUI(t *testing.T) {
	d := apiAssertWindow(t)
	spec := d.app.api.activeRequestSpec()
	if !d.applyAPIAssertInput("status||=|200") {
		t.Fatal("add status assert failed")
	}
	if !d.applyAPIAssertInput("json|data.id|=|7") {
		t.Fatal("add json assert failed")
	}
	if len(spec.asserts) != 2 {
		t.Fatalf("asserts=%d", len(spec.asserts))
	}
	// 删除下标 0
	if !d.deleteAPIAssertAt(0) {
		t.Fatal("delete assert failed")
	}
	if len(spec.asserts) != 1 || spec.asserts[0].Kind != apiAssertJSON {
		t.Fatalf("after delete: %+v", spec.asserts)
	}
	// 非法输入不添加
	if d.applyAPIAssertInput("bad") {
		t.Fatal("invalid assert must be rejected")
	}
	if len(spec.asserts) != 1 {
		t.Fatalf("invalid input changed asserts: %d", len(spec.asserts))
	}
}

func TestAPIAssertFreezeAtSend(t *testing.T) {
	d := apiAssertWindow(t)
	d.applyAPIAssertInput("status||=|201")
	frozen := d.freezeAssertionsForSend()
	if len(frozen) != 1 {
		t.Fatalf("frozen=%d", len(frozen))
	}
	// 冻结后再改断言，快照不受影响
	d.applyAPIAssertInput("status||=|500")
	if len(frozen) != 1 || frozen[0].Value != "201" {
		t.Fatal("frozen snapshot mutated by later edit")
	}
	// 评估用快照（201 命中）
	resp := &apiResponse{code: 201, body: `{}`}
	res := evaluateAPIAsserts(frozen, resp)
	if len(res) != 1 || !res[0].Pass {
		t.Fatalf("frozen assert eval=%+v", res)
	}
}

func TestAPIAssertPersistRoundTrip(t *testing.T) {
	// encode/decode 已测；此处验证 spec->config->spec 保留断言
	spec := apiRequestSpec{id: "r", name: "n", method: "GET", url: "http://h",
		asserts: []apiAssert{{Kind: apiAssertStatus, Op: "=", Value: "200"}}}
	cfg := apiConfigFromSpec("c", spec)
	back := apiSpecFromConfig(cfg)
	if len(back.asserts) != 1 || back.asserts[0].Value != "200" {
		t.Fatalf("assert roundtrip lost: %+v", back.asserts)
	}
}
