package main

import (
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func apiP1FocusBody(d *nativeWindow) {
	d.hits.reset()
	d.hits.addFocus(box(0, 0, d.px(100), d.px(30)), act("api-body", "", 0), "请求体")
	for i := 0; i < d.hits.focusCount(); i++ {
		h, _ := d.hits.focusRect(i)
		if h.action.kind == "api-body" {
			d.focusIndex = i
			return
		}
	}
}

func TestAPIXMLAssertAndFlowExtract(t *testing.T) {
	soap11 := `<?xml version="1.0" encoding="UTF-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/">
  <soap:Body>
    <ns:GetUserResponse xmlns:ns="http://example.com/user">
      <ns:Code>OK</ns:Code>
      <ns:Message>Hello SOAP</ns:Message>
      <ns:SessionId>sess-42</ns:SessionId>
      <ns:Items><ns:Item status="ok"><ns:Name>Alpha</ns:Name></ns:Item><ns:Item><ns:Name>Beta</ns:Name></ns:Item></ns:Items>
      <ns:Result status="success">DONE</ns:Result>
    </ns:GetUserResponse>
  </soap:Body>
</soap:Envelope>`
	soap12 := strings.ReplaceAll(soap11, "http://schemas.xmlsoap.org/soap/envelope/", "http://www.w3.org/2003/05/soap-envelope")
	if apiSOAPVersion(soap11) != "1.1" || apiSOAPVersion(soap12) != "1.2" {
		t.Fatal("SOAP version recognition failed")
	}
	for _, raw := range []string{soap11, soap12} {
		for _, tc := range []struct{ expr, want string }{
			{"Envelope.Body.GetUserResponse.Code", "OK"},
			{"//Code", "OK"},
			{"//Item[0].Name", "Alpha"},
			{"//Result/@status", "success"},
		} {
			if got, ok := xmlPathLookup(raw, tc.expr); !ok || got != tc.want {
				t.Fatalf("xmlPathLookup(%q)=%q,%v want %q", tc.expr, got, ok, tc.want)
			}
		}
	}
	if _, ok := xmlPathLookup("<a><b>1</b></a>", "//b/text()"); ok {
		t.Fatal("unexpected xml path syntax accepted")
	}
	resp := &apiResponse{status: "200 OK", code: 200, body: soap11}
	asserts := []apiAssert{
		{Kind: apiAssertXML, Key: "Envelope.Body.GetUserResponse.Code", Op: "=", Value: "OK"},
		{Kind: apiAssertXML, Key: "//Message", Op: "contains", Value: "SOAP"},
		{Kind: apiAssertXML, Key: "//Item[0].Name", Op: "exists"},
		{Kind: apiAssertXML, Key: "//Result/@status", Op: "=", Value: "success"},
		{Kind: apiAssertXML, Key: "//Missing", Op: "exists"},
	}
	got := evaluateAPIAsserts(asserts, resp)
	for i, want := range []bool{true, true, true, true, false} {
		if got[i].Pass != want {
			t.Fatalf("assert %d pass=%v want %v reason=%q", i, got[i].Pass, want, got[i].Reason)
		}
	}
	tr := &apiResponse{body: soap11, truncate: true}
	if r := evaluateOneAssert(asserts[0], tr, nil, false); r.Pass || !strings.Contains(r.Reason, "响应已截断，无法完整解析 XML") {
		t.Fatalf("truncated XML assert reason=%q pass=%v", r.Reason, r.Pass)
	}
	if parsed, ok := parseAPIAssertInput("xml|//Code|=|OK"); !ok || parsed.Kind != apiAssertXML || parsed.Key != "//Code" {
		t.Fatal("apiAssertXML not wired to UI label/parser")
	}
	foundXML := false
	for _, k := range apiAssertKindCycle {
		if k == apiAssertXML {
			foundXML = true
		}
	}
	if !foundXML {
		t.Fatal("apiAssertKindCycle missing XML")
	}

	rules, err := apiRules("sid=xml://SessionId;code=xml:Envelope.Body.GetUserResponse.Code")
	if err != nil {
		t.Fatal(err)
	}
	run := &apiFlowRun{rules: rules}
	run.capture(200, http.Header{}, []byte(soap11), false)
	if run.values["sid"] != "sess-42" || run.values["code"] != "OK" || run.missing != "" {
		t.Fatalf("xml flow values=%v missing=%q", run.values, run.missing)
	}
	if _, err := apiRules("bad=xml:"); err == nil {
		t.Fatal("empty xml expression accepted")
	}
}

func TestAPICodegenMultiLanguageRedacted(t *testing.T) {
	a := &apiState{
		method: "POST", url: "https://api.example.test/orders/{{id}}", body: `{"name":"demo"}`, bodyType: apiBodyJSON,
		proxyURL: "http://127.0.0.1:7890", insecureTLS: true,
		headers: []apiHeader{
			{key: "X-Keep", value: "yes"},
			{key: "X-Off", value: "do-not-emit", disabled: true},
			{key: "Authorization", value: "Bearer secret-token-value", secret: true},
			{key: "X-API-Key", value: "super-api-key"},
			{key: "Cookie", value: "sid=cookie-secret"},
		},
	}
	codes := map[string]string{}
	for _, lang := range []string{"curl", "go", "python", "powershell"} {
		codes[lang] = apiGenerateCode(a, lang)
	}
	if codes["curl"] != apiCurlCommand(a) || !strings.Contains(codes["curl"], "curl -X POST") ||
		!strings.Contains(codes["curl"], " -k") || !strings.Contains(codes["curl"], " -x ") {
		t.Fatalf("curl codegen mismatch: %q", codes["curl"])
	}
	for _, lang := range []string{"go", "python", "powershell"} {
		c := codes[lang]
		for _, want := range []string{"POST", "https://api.example.test/orders/{{id}}", "demo", "X-Keep"} {
			if !strings.Contains(c, want) {
				t.Fatalf("%s code missing %q: %s", lang, want, c)
			}
		}
		for _, secret := range []string{"do-not-emit", "secret-token-value", "super-api-key", "cookie-secret", "X-Off", "X-API-Key", "Cookie"} {
			if strings.Contains(c, secret) {
				t.Fatalf("%s code leaked %q: %s", lang, secret, c)
			}
		}
	}
	if !strings.Contains(codes["go"], "net/http") || !strings.Contains(codes["go"], "http.NewRequest") || !strings.Contains(codes["go"], "InsecureSkipVerify") || !strings.Contains(codes["go"], "Timeout") {
		t.Fatal("go codegen lacks net/http or TLS hints")
	}
	if !strings.Contains(codes["python"], "requests") || !strings.Contains(codes["python"], "headers") || !strings.Contains(codes["python"], "json=") || !strings.Contains(codes["python"], "proxies") || !strings.Contains(codes["python"], "verify=False") {
		t.Fatal("python codegen lacks requests pieces")
	}
	if !strings.Contains(codes["powershell"], "Invoke-RestMethod") || !strings.Contains(codes["powershell"], "TimeoutSec") {
		t.Fatal("powershell codegen missing Invoke-RestMethod")
	}
	if apiGenerateCode(a, "ruby") != "" {
		t.Fatal("unknown codegen language should be empty")
	}
	// Curl dropdown exposes all language entries and the selected handler writes clipboard.
	d := apiUXWindow(t)
	d.app.api = *a
	items := d.toolPopupItems("api-curl-menu")
	seen := map[string]bool{}
	for _, it := range items {
		seen[it.value] = true
	}
	for _, v := range []string{"copy", "copy-go", "copy-python", "copy-powershell"} {
		if !seen[v] {
			t.Fatalf("api-curl-menu missing %q", v)
		}
	}
	prev := clipboardWriter
	t.Cleanup(func() { clipboardWriter = prev })
	clip := ""
	clipboardWriter = func(_ uintptr, s string) bool { clip = s; return true }
	d.copyAPICode("go")
	if !strings.Contains(clip, "http.NewRequest") {
		t.Fatal("copyAPICode did not write Go code to clipboard")
	}
}

func TestAPIBodyMultiStepUndoRedoAndSelection(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.body = ""
	a.bodyEditor = apiBodyEditor{}
	for _, ch := range []string{"a", "b", "c", "d", "e"} {
		a.editBody(ch, false, false)
	}
	if a.body != "abcde" {
		t.Fatalf("after 5 edits body=%q", a.body)
	}
	apiP1FocusBody(d)
	for i := 0; i < 3; i++ {
		if !d.apiFieldControl(26) {
			t.Fatalf("ctrl+z %d returned false", i)
		}
	}
	if a.body != "ab" {
		t.Fatalf("after 3 undo body=%q", a.body)
	}
	for i := 0; i < 2; i++ {
		if !d.apiFieldControl(25) {
			t.Fatalf("ctrl+y %d returned false", i)
		}
	}
	if a.body != "abcd" {
		t.Fatalf("after 2 redo body=%q", a.body)
	}
	// Bounded history: never more than 64 snaps.
	a.body, a.bodyEditor = "", apiBodyEditor{}
	for i := 0; i < 70; i++ {
		a.editBody("x", false, false)
	}
	if len(a.bodyEditor.undoStack) > 64 {
		t.Fatalf("undo stack not bounded: %d", len(a.bodyEditor.undoStack))
	}

	// Local selection copy and replacement.
	a.body, a.bodyEditor = "hello world", apiBodyEditor{}
	e := a.editor()
	e.pos, e.selAnchor, e.selStart, e.selEnd = 11, 6, 6, 11
	prev := clipboardWriter
	t.Cleanup(func() { clipboardWriter = prev })
	clip := ""
	clipboardWriter = func(_ uintptr, s string) bool { clip = s; return true }
	apiP1FocusBody(d)
	if !d.apiFieldControl(3) || clip != "world" {
		t.Fatalf("selection copy=%q", clip)
	}
	if !d.apiFieldEdit("WORLD", false) || a.body != "hello WORLD" {
		t.Fatalf("selection replace body=%q", a.body)
	}
	if _, _, has := a.bodySelection(); has {
		t.Fatal("selection remained after replacement")
	}
}

func TestAPIResponseLineDiffAndModalGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	a := &d.app.api
	a.sendScope = "diff-scope"

	oldJSON := "{\n  \"a\": 1,\n  \"b\": 2,\n  \"c\": 3\n}"
	newJSON := "{\n  \"a\": 1,\n  \"b\": 20,\n  \"c\": 3,\n  \"d\": 4\n}"
	if apiCanShowResponseDiff(a) {
		t.Fatal("diff unexpectedly available before second response")
	}
	a.acceptAPIResponse(&apiResponse{reqID: 1, status: "200 OK", code: 200, body: oldJSON, elapsed: 20 * time.Millisecond})
	a.acceptAPIResponse(&apiResponse{reqID: 2, status: "200 OK", code: 200, body: newJSON, elapsed: 30 * time.Millisecond})
	if !apiCanShowResponseDiff(a) || a.responseBodyDiff.BeforeBody != oldJSON || a.responseBodyDiff.AfterBody != newJSON {
		t.Fatalf("body diff snapshot unavailable: %+v", a.responseBodyDiff)
	}
	for _, pair := range [][2]string{{oldJSON, newJSON}, {"<root>\n  <a>1</a>\n  <b>2</b>\n</root>", "<root>\n  <a>1</a>\n  <b>3</b>\n  <c/>\n</root>"}} {
		res := apiLineDiff(pair[0], pair[1])
		if res.Added == 0 || res.Removed == 0 || res.TooLarge {
			t.Fatalf("line diff counts add=%d del=%d large=%v for %q", res.Added, res.Removed, res.TooLarge, pair[1])
		}
		sawAdd, sawDel := false, false
		for _, e := range res.Entries {
			if e.Kind == apiLineDiffAdd {
				sawAdd = true
			}
			if e.Kind == apiLineDiffDelete {
				sawDel = true
			}
		}
		if !sawAdd || !sawDel {
			t.Fatal("line diff missing +/- kinds")
		}
		u := apiUnifiedDiffText(pair[0], pair[1])
		if !strings.Contains(u, "\n+") || !strings.Contains(u, "\n-") || !strings.Contains(u, "@@") {
			t.Fatalf("unified diff malformed: %q", u)
		}
	}
	huge := strings.Repeat("line\n", apiResponseDiffMaxLines+1)
	if r := apiLineDiff(huge, "x"); !r.TooLarge || r.Message == "" {
		t.Fatal("large response diff did not degrade to提示")
	}
	// 弹窗段迁至真实 owned WinUI 窗口发送消息与鼠标点击（不调用已删除的旧布局/点击函数）。
	prevWriter := clipboardWriter
	t.Cleanup(func() { clipboardWriter = prevWriter })
	clip := ""
	clipboardWriter = func(_ uintptr, text string) bool { clip = text; return true }
	wantUnified := apiUnifiedDiffText(oldJSON, newJSON)

	if !d.openAPIResponseDiff() || d.modal.kind != modalAPIDiff || d.modal.apiDiff == nil || d.modal.winuiWin == nil {
		t.Fatal("modalAPIDiff WinUI modal did not open")
	}
	mh := snapshotOwnedModal(t, d)
	st := d.modal.apiDiff
	// 向真实 owned HWND 发送滚轮消息。
	wpt := wapi.POINT{X: (st.diffBox.Left + st.diffBox.Right) / 2, Y: (st.diffBox.Top + st.diffBox.Bottom) / 2}
	wapi.ClientToScreen(mh, &wpt)
	wapi.SendMessageW(mh, 0x020A, uintptr(65536-120)<<16, packPoint16(wpt))
	// 向真实 owned HWND 发送复制按钮鼠标按下/抬起消息。
	clickPt := wapi.POINT{X: (st.copyR.Left + st.copyR.Right) / 2, Y: (st.copyR.Top + st.copyR.Bottom) / 2}
	wapi.SendMessageW(mh, 0x0201, 1, packPoint16(clickPt))
	wapi.SendMessageW(mh, 0x0202, 0, packPoint16(clickPt))
	if clip != wantUnified || !d.modal.open {
		t.Fatalf("modalAPIDiff copy via real messages mismatch or closed: len=%d want=%d open=%v", len(clip), len(wantUnified), d.modal.open)
	}
	// 向真实 owned HWND 发送关闭按钮消息。
	closePt := wapi.POINT{X: (st.closeR.Left + st.closeR.Right) / 2, Y: (st.closeR.Top + st.closeR.Bottom) / 2}
	wapi.SendMessageW(mh, 0x0201, 1, packPoint16(closePt))
	wapi.SendMessageW(mh, 0x0202, 0, packPoint16(closePt))
	if d.modal.open || d.modal.apiDiff != nil || d.modal.winuiWin != nil {
		t.Fatal("modalAPIDiff close button via real messages did not close")
	}
	// Fresh open/close rounds must not leak GDI/USER handles.
	beforeGDI, beforeUSER := gdiHandleCount(), userHandleCount()
	for i := 0; i < 5; i++ {
		if !d.openAPIResponseDiff() {
			t.Fatalf("cycle %d: open failed", i)
		}
		if d.modal.kind != modalAPIDiff || d.modal.apiDiff == nil || d.modal.winuiWin == nil {
			t.Fatalf("cycle %d: modal kind mismatch", i)
		}
		_ = snapshotOwnedModal(t, d)
		if i%2 == 0 {
			wapi.SendMessageW(snapshotOwnedModalHWNDForP33(d), wapi.WM_KEYDOWN, 27, 0)
		} else {
			d.closeModal()
		}
		if d.modal.open || d.modal.apiDiff != nil || d.modal.winuiWin != nil {
			t.Fatalf("cycle %d: modal still open", i)
		}
	}
	afterGDI, afterUSER := gdiHandleCount(), userHandleCount()
	if beforeGDI <= 0 || beforeUSER <= 0 || afterGDI > beforeGDI || afterUSER > beforeUSER {
		t.Fatalf("modalAPIDiff handle growth: GDI %d->%d USER %d->%d", beforeGDI, afterGDI, beforeUSER, afterUSER)
	}
	t.Logf("modalAPIDiff WinUI 5 cycles GDI %d -> %d USER %d -> %d", beforeGDI, afterGDI, beforeUSER, afterUSER)
}

var _ = wapi.RECT{}
