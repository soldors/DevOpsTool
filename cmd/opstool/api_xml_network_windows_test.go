package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/uitest"
	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/apicfg"
)

func TestAPIXMLValidatePrettyMinifyAndTree(t *testing.T) {
	soap := `<?xml version="1.0" encoding="UTF-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><GetPrice xmlns="urn:p"><sku>A-1</sku><note><![CDATA[1 < 2 & 3]]></note></GetPrice></soap:Body></soap:Envelope>`
	if line, err := validateAPIXML(soap); err != nil || line != 0 {
		t.Fatalf("valid SOAP rejected: line=%d err=%v", line, err)
	}
	if v := apiSOAPVersion(soap); v != "1.1" {
		t.Fatalf("SOAP version = %q, want 1.1", v)
	}
	pretty, ok := apiXMLPretty(soap)
	if !ok || !strings.Contains(pretty, "\n  ") {
		t.Fatalf("pretty failed: %q ok=%v", pretty, ok)
	}
	if !strings.Contains(pretty, "<![CDATA[1 < 2 & 3]]>") {
		t.Fatalf("CDATA lost in pretty output: %q", pretty)
	}
	if !strings.Contains(pretty, `<?xml version="1.0" encoding="UTF-8"?>`) {
		t.Fatalf("XML declaration lost: %q", pretty)
	}
	min, ok := apiXMLMinify(pretty)
	if !ok || strings.Contains(min, "\n") || strings.Contains(min, "> <") {
		t.Fatalf("minify failed: %q ok=%v", min, ok)
	}
	nodes, err := parseAPIXMLTree(pretty)
	if err != nil || len(nodes) < 6 {
		t.Fatalf("tree parse failed: nodes=%d err=%v", len(nodes), err)
	}
	foundSKU := false
	for _, n := range nodes {
		if n.key == "sku" && n.value == "A-1" {
			foundSKU = true
		}
	}
	if !foundSKU {
		t.Fatalf("tree missing leaf text: %+v", nodes)
	}
	// SOAP 1.2 与非法 XML 行号。
	if v := apiSOAPVersion(apiSOAPTemplate("1.2")); v != "1.2" {
		t.Fatalf("SOAP 1.2 template version = %q", v)
	}
	broken := "<root>\n  <a>\n</root>"
	line, err := validateAPIXML(broken)
	if err == nil || line < 2 {
		t.Fatalf("broken XML should report line >= 2: line=%d err=%v", line, err)
	}
	// 多根与深度保护。
	if _, err := decodeAPIXML("<a/><b/>"); err == nil || !strings.Contains(err.Error(), "多个顶级根元素") {
		t.Fatalf("multi-root must fail: %v", err)
	}
	deep := strings.Repeat("<a>", 130) + "x" + strings.Repeat("</a>", 130)
	if _, err := decodeAPIXML(deep); err == nil {
		t.Fatal("depth limit must reject 130 nested elements")
	}
}

func TestAPIBodyKindXMLContentTypesAndValidation(t *testing.T) {
	soap11 := apiSOAPTemplate("1.1")
	ct, body := prepareAPIBody(apiBodyXML, soap11, nil)
	if ct != "text/xml; charset=utf-8" || body != soap11 {
		t.Fatalf("SOAP 1.1 ct=%q body=%q", ct, body)
	}
	soap12 := apiSOAPTemplate("1.2")
	ct, _ = prepareAPIBody(apiBodyXML, soap12, nil)
	if ct != "application/soap+xml; charset=utf-8" {
		t.Fatalf("SOAP 1.2 ct=%q", ct)
	}
	ct, _ = prepareAPIBody(apiBodyXML, "<root/>", []apiHeader{{key: "Content-Type", value: "application/xml"}})
	if ct != "" {
		t.Fatalf("manual Content-Type must not be overridden: %q", ct)
	}
	if err := validateAPIBody(apiBodyXML, "<root><a>1</a></root>"); err != nil {
		t.Fatalf("valid XML body rejected: %v", err)
	}
	if err := validateAPIBody(apiBodyXML, "<root><a>1</root>"); err == nil {
		t.Fatal("invalid XML body must fail")
	}
	if err := validateAPIBody(apiBodyJSON, `{"a":1}`); err != nil {
		t.Fatalf("JSON body validation broken: %v", err)
	}
}

func TestAPIXMLHighlightSpansMatchInput(t *testing.T) {
	samples := []string{
		`<?xml version="1.0"?>`,
		`<!-- multi`,
		`line comment -->`,
		`<soap:Envelope xmlns:soap="urn:s" id='1'>`,
		`<![CDATA[`,
		`<raw>1 < 2 &amp; 3</raw>`,
		`]]>`,
		`</soap:Envelope>`,
	}
	rows := make([]apiCodeRow, 0, len(samples))
	for _, s := range samples {
		rows = append(rows, apiCodeRow{text: s})
	}
	got := apiXMLSpanRows(rows)
	for i, spans := range got {
		var joined strings.Builder
		for _, sp := range spans {
			joined.WriteString(sp.text)
		}
		if joined.String() != rows[i].text {
			t.Fatalf("span row %d mismatch: %q != %q", i, joined.String(), rows[i].text)
		}
	}
	// 增强着色种类：注释 / CDATA / 声明 / 属性名 / 尖括号 / 实体。
	spans := apiXMLSpans(`<?xml version="1.0"?><a k="v">&amp;</a><!--c-->`)
	kinds := map[apiJSONTokenKind]bool{}
	for _, s := range spans {
		kinds[s.kind] = true
	}
	for _, k := range []apiJSONTokenKind{apiJSONKey, apiJSONString, apiTokXMLAttrName, apiTokXMLComment, apiTokXMLDecl, apiTokXMLPunct, apiTokXMLEntity} {
		if !kinds[k] {
			t.Fatalf("missing XML token kind %v in %+v", k, spans)
		}
	}
	for _, theme := range []colorToken{lightTheme, darkTheme} {
		if apiJSONColor(theme, apiTokXMLComment) == apiJSONColor(theme, apiJSONKey) {
			t.Fatal("comment and tag must use distinct semantic colors")
		}
	}
}

func TestAPIXMLRequestBodyAndResponseModes(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.bodyType = apiBodyXML
	a.body = soapCompactForTest()
	if !d.formatAPIRequestBody() || !strings.Contains(a.body, "\n") {
		t.Fatalf("XML body format failed: %q", a.body)
	}
	if !d.minifyAPIRequestBody() || strings.Contains(a.body, "\n") {
		t.Fatalf("XML body minify failed: %q", a.body)
	}
	d.validateBody()
	if got := a.editor().diagnostic; got != "XML 格式正确" {
		t.Fatalf("diagnostic=%q", got)
	}
	// SOAP 模板按钮选中后直接切换 XML 并插入信封。
	d.toolPopup = toolPopup{kind: "api-soap-template", items: d.toolPopupItems("api-soap-template")}
	d.toolPopupChoose(1)
	if a.bodyType != apiBodyXML || apiSOAPVersion(a.body) != "1.2" {
		t.Fatalf("SOAP template did not apply: kind=%v version=%q", a.bodyType, apiSOAPVersion(a.body))
	}
	// 响应 XML 的格式化 / 压缩 / 树形。
	raw := `<?xml version="1.0"?><resp><code>200</code></resp>`
	a.response = &apiResponse{status: "200 OK", code: 200, body: raw, headers: []apiHeader{{key: "Content-Type", value: "application/xml"}}}
	if !d.setResponseMode("格式化") || !strings.Contains(a.response.body, "\n") {
		t.Fatalf("XML response format failed: %q", a.response.body)
	}
	if !d.setResponseMode("压缩") || strings.Contains(a.response.body, "\n") {
		t.Fatalf("XML response minify failed: %q", a.response.body)
	}
	if !d.setResponseMode("树形") || len(a.response.tree) < 3 {
		t.Fatalf("XML response tree failed: %+v", a.response.tree)
	}
	if !d.setResponseMode("") || a.response.body != raw {
		t.Fatalf("restore raw failed: %q", a.response.body)
	}
}

func soapCompactForTest() string {
	return `<?xml version="1.0"?><soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><Ping><id>1</id></Ping></soap:Body></soap:Envelope>`
}

func TestAPICurlImportExportXMLTLSProxy(t *testing.T) {
	d := apiUXWindow(t)
	cmd := "curl -k -x 'socks5://127.0.0.1:1080' -X POST 'https://api.test/soap' -H 'Content-Type: application/xml' --data-raw '<Envelope><Body/></Envelope>'"
	draft, err := parseCurlCommand(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if !draft.InsecureTLS || draft.ProxyURL != "socks5://127.0.0.1:1080" || draft.BodyType != apiBodyXML {
		t.Fatalf("cURL import lost options: %+v", draft)
	}
	if !d.importAPICurl(cmd) {
		t.Fatal("importAPICurl failed")
	}
	a := &d.app.api
	if !a.insecureTLS || a.proxyURL != "socks5://127.0.0.1:1080" || a.bodyType != apiBodyXML {
		t.Fatalf("draft state lost options: insecure=%v proxy=%q bodyType=%v", a.insecureTLS, a.proxyURL, a.bodyType)
	}
	out := apiCurlCommand(a)
	if !strings.Contains(out, " -k") || !strings.Contains(out, "-x 'socks5://127.0.0.1:1080'") {
		t.Fatalf("cURL export missing network options: %q", out)
	}
	// 代理内嵌凭据与 -U 必须被拒绝。
	for _, bad := range []string{
		"curl -x 'http://user:pass@127.0.0.1:7890' https://api.test",
		"curl -U 'user:pass' -x http://127.0.0.1:7890 https://api.test",
	} {
		if _, err := parseCurlCommand(bad); err == nil {
			t.Fatalf("proxy credentials must be rejected: %q", bad)
		}
	}
	// 导出后再导入应完整往返。
	if _, err := parseCurlCommand(out); err != nil {
		t.Fatalf("exported cURL failed to re-import: %v\n%s", err, out)
	}
}

func TestAPINetworkModalValidationAndApply(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := apiUXWindow(t)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleAPI
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{{id: "r1", name: "请求", method: "GET", url: "https://example.test/api"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.proxyURL = "http://user:pass@127.0.0.1:7890"
	a.insecureTLS = true
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	if !d.modal.open || d.modal.kind != modalAPINetwork || d.modal.networkUI == nil {
		t.Fatal("network modal did not open")
	}
	st := d.modal.networkUI
	snapshotOwnedModal(t, d)
	clickOwnedModal(t, d, st.saveRect)
	_ = d.modal.winuiWin.Snapshot()
	if !d.modal.open || st.draft.err == "" || !strings.Contains(st.draft.err, "不得内嵌") {
		t.Fatal("embedded proxy credentials must be rejected by modal")
	}
	if a.proxyURL != "http://user:pass@127.0.0.1:7890" || a.activeRequestSpec().proxyURL != "" {
		t.Fatal("rejected validation wrote runtime or spec")
	}
	proxyEdit := p19VisibleEditInRect(t, d, st.proxyShell)
	p19SetEditText(proxyEdit, "socks5://{{proxy_addr}}")
	_ = d.modal.winuiWin.Snapshot()
	if st.draft.proxyURL != "socks5://{{proxy_addr}}" || !st.draft.insecureTLS {
		t.Fatalf("draft not synced from edits: %+v", st.draft)
	}
	clickOwnedModal(t, d, st.saveRect)
	if d.modal.open {
		t.Fatalf("network modal failed to save/close: err=%q", st.draft.err)
	}
	if !a.insecureTLS || a.proxyURL != "socks5://{{proxy_addr}}" || a.sshRoute != "" {
		t.Fatalf("modal did not apply network options: %+v", a)
	}
	spec := a.activeRequestSpec()
	if !spec.insecureTLS || spec.proxyURL != a.proxyURL {
		t.Fatalf("active spec did not receive network options: %+v", spec)
	}
	snap := a.snapshotAPIRequest().request()
	if !snap.InsecureTLS || snap.ProxyURL != "socks5://{{proxy_addr}}" {
		t.Fatalf("apicfg.Request lost network options: %+v", snap)
	}
	// 切换到 SSH 模式时代理被清空（互斥）。
	a.proxyURL, a.sshRoute, a.insecureTLS = "", "", false
	d.app.ssh.hosts = []sshHost{{id: "ssh-1", name: "jump-1", host: "10.0.0.1", port: "22", user: "ops"}}
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	if !d.modal.open || d.modal.networkUI == nil {
		t.Fatal("SSH validation reopen failed")
	}
	st = d.modal.networkUI
	d.apiNetworkSetMode("ssh")
	if st.draft.sshRoute != "ssh-1" {
		t.Fatalf("SSH mode did not default route: %q", st.draft.sshRoute)
	}
	_ = d.modal.winuiWin.Snapshot()
	clickOwnedModal(t, d, st.saveRect)
	if a.proxyURL != "" || a.sshRoute != "ssh-1" || a.insecureTLS {
		t.Fatalf("SSH mode must clear proxy: %+v", a)
	}
	if got := apiNetworkExportLabel(a); !strings.Contains(got, "ssh-1") {
		t.Fatalf("export label=%q", got)
	}
}

func TestAPINetworkModalLayoutAndPaint(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := apiUXWindow(t)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.app.api.proxyURL = "http://127.0.0.1:7890"
	d.app.api.insecureTLS = true
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	if !d.modal.open || d.modal.kind != modalAPINetwork || d.modal.networkUI == nil || d.modal.winuiWin == nil {
		t.Fatal("network modal did not open as WinUI owned window")
	}
	h := snapshotOwnedModal(t, d)
	p19ResizeModal(t, d, h, 560, 700)
	ui := d.modal.networkUI
	shot := d.modal.winuiWin.Snapshot()
	if shot == nil {
		t.Fatal("network modal snapshot unavailable")
	}
	if ui.saveRect.Right <= ui.saveRect.Left || ui.cancelRect.Right <= ui.cancelRect.Left || ui.insecureRect.Bottom <= ui.insecureRect.Top {
		t.Fatalf("network modal layout incomplete: %+v", ui)
	}
	W, H := int32(shot.Bounds().Dx()), int32(shot.Bounds().Dy())
	if ui.saveRect.Right > W || ui.saveRect.Bottom > H || ui.cancelRect.Left < 0 || ui.cancelRect.Bottom > H ||
		ui.body.Top >= ui.body.Bottom || ui.footerTop != ui.body.Bottom || ui.footerTop <= 0 || ui.footerTop >= H {
		t.Fatalf("network modal rects outside snapshot %dx%d: body=%+v footer=%d save=%+v cancel=%+v", W, H, ui.body, ui.footerTop, ui.saveRect, ui.cancelRect)
	}
	if ui.saveRect.Left < ui.cancelRect.Right {
		t.Fatalf("save/cancel overlap: cancel=%+v save=%+v", ui.cancelRect, ui.saveRect)
	}
	// 点击 TLS 开关可切换。
	before := ui.draft.insecureTLS
	clickOwnedModal(t, d, ui.insecureRect)
	if d.modal.winuiWin.Snapshot() == nil || ui.draft.insecureTLS == before {
		t.Fatal("TLS toggle did not change draft")
	}
	if ui.draft.insecureTLS {
		t.Fatalf("TLS toggle state after click wrong: %v", ui.draft.insecureTLS)
	}
}

func TestAPISSHRouteClearsProxyURLForMutualExclusion(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	defer d.closeMenuPopup()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	d.app.module = moduleAPI
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "测试集", reqs: []apiRequestSpec{{
		id: "r1", name: "请求", method: "GET", url: "https://api.example.com/v1/items",
		proxyURL: "http://127.0.0.1:7890", sshRoute: "",
	}}}}
	a.activeColl, a.activeReq = 0, 0
	a.proxyURL, a.sshRoute = "http://127.0.0.1:7890", ""
	d.app.ssh.hosts = []sshHost{{id: "ssh-2", name: "jump-2", host: "10.0.0.2", port: "22", user: "ops"}}
	d.hits.reset()
	d.hits.addFocus(box(0, 0, d.px(160), d.px(28)), act("api-ssh-route", "", 0), "SSH 隧道")

	// 在配过代理的前提下经 SSH 路线选择非空主机 id。
	d.dispatch(act("api-ssh-route", "", 0))
	if !d.explorerMenu.open || d.explorerMenu.onChoose == nil {
		t.Fatalf("api-ssh-route did not open route menu (open=%v)", d.explorerMenu.open)
	}
	choose := d.explorerMenu.onChoose
	choose("route:ssh-2")
	d.closeMenuPopup()

	if a.proxyURL != "" || a.sshRoute != "ssh-2" {
		t.Fatalf("SSH route did not clear proxyURL: proxy=%q ssh=%q", a.proxyURL, a.sshRoute)
	}
	spec := a.activeRequestSpec()
	if spec == nil || spec.proxyURL != "" || spec.sshRoute != "ssh-2" {
		t.Fatalf("active spec not synced: %+v", spec)
	}
	fr, err := apicfg.FreezeRequest(apiConfigFromSpec("c1", *spec), nil)
	if err != nil {
		t.Fatalf("FreezeRequest failed: %v", err)
	}
	if ce := apicfg.ValidateFrozen(fr); ce != nil {
		t.Fatalf("ValidateFrozen rejected SSH-only frozen request: %v", ce)
	}
}

// Windows may initialize text services asynchronously on first EDIT focus.
// Exercise the same focus/visibility transitions before both API handle tests.
// Measurement is independent and still requires zero net growth.
func warmAPIEditCycles(cycle func()) {
	for range 10 {
		cycle()
		time.Sleep(100 * time.Millisecond)
	}
}

func TestAPINetworkModalHidesProxyEditInDirectAndSSHModes(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	defer d.closeModal()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	d.app.module = moduleAPI

	// 准备 live 持久化存储与已保存请求。
	store, err := apicfg.Open(filepath.Join(t.TempDir(), "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c1", Name: "测试集"}); err != nil {
		t.Fatal(err)
	}
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "测试集", reqs: []apiRequestSpec{{
		id: "r1", name: "请求", method: "GET", url: "https://saved.example.com/api", proxyURL: "http://127.0.0.1:7890",
	}}}}
	a.activeColl, a.activeReq = 0, 0
	a.liveMode = true
	d.live = &liveWorkbench{api: &apiLive{store: store}}
	initialReq := apiConfigFromSpec("c1", a.collections[0].reqs[0])
	if err := store.SaveRequest(initialReq); err != nil {
		t.Fatal(err)
	}
	// 模拟编辑器存在未保存的 URL 草稿，落盘网络设置时绝不能覆盖 spec.url 写到磁盘。
	a.url = "https://unsaved-draft.example.com/other"
	d.app.ssh.hosts = []sshHost{
		{id: "h1", name: "ssh-1", host: "10.0.0.1", port: "22", user: "ops"},
		{id: "h2", name: "ssh-2", host: "10.0.0.2", port: "22", user: "ops"},
	}

	// 预热一个完整打开/关闭周期，排除共享 GDI 缓存分配。
	a.proxyURL, a.sshRoute = "", ""
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	d.closeModal()

	// 1. 三种初始态：proxy 输入框只在 proxy 模式挂载；隐藏字段不创建/不参与命中与 Tab。
	for _, mode := range []string{"direct", "ssh", "proxy"} {
		switch mode {
		case "proxy":
			a.proxyURL, a.sshRoute = "http://127.0.0.1:7890", ""
		case "ssh":
			a.proxyURL, a.sshRoute = "", "h1"
		default:
			a.proxyURL, a.sshRoute = "", ""
		}
		p19ActivateOwner(d.hwnd)
		d.openAPINetworkModal()
		if !d.modal.open || d.modal.networkUI == nil || d.modal.network == nil || d.modal.network.mode != mode {
			t.Fatalf("modal open/mode mismatch for %q: %+v", mode, d.modal.network)
		}
		h := snapshotOwnedModal(t, d)
		p19ResizeModal(t, d, h, 560, 720)
		st := d.modal.networkUI
		edits := p19OwnedModalEdits(t, d)
		wantEdits := 3
		if mode == "proxy" {
			wantEdits = 4
		}
		if len(edits) != wantEdits {
			t.Fatalf("mode %q native edits=%d want %d (hidden field must not mount)", mode, len(edits), wantEdits)
		}
		if mode == "proxy" {
			if edit := p19VisibleEditInRect(t, d, st.proxyShell); nativeEditText(edit) != a.proxyURL {
				t.Fatalf("proxy edit text=%q want %q", nativeEditText(edit), a.proxyURL)
			}
		}
		if d.modal.winuiWin.Snapshot() == nil {
			t.Fatalf("mode %q snapshot failed", mode)
		}
		d.closeModal()
	}
	cycle := func() {
		a.proxyURL, a.sshRoute = "", ""
		p19ActivateOwner(d.hwnd)
		d.openAPINetworkModal()
		_ = d.modal.winuiWin.Snapshot()
		d.apiNetworkSetMode("proxy")
		_ = d.modal.winuiWin.Snapshot()
		d.apiNetworkSetMode("ssh")
		_ = d.modal.winuiWin.Snapshot()
		d.closeModal()
	}
	warmAPIEditCycles(cycle)
	flushIconGDI.Call()
	gdiBefore, userBefore, err := uitest.StableHandleBaseline(func() (int, int) { return gdiHandleCount(), userHandleCount() })
	if err != nil {
		t.Fatal(err)
	}
	for range 6 {
		cycle()
	}
	flushIconGDI.Call()
	gdiAfter := gdiHandleCount()
	userAfter := userHandleCount()
	t.Logf("network modal GDI %d -> %d USER %d -> %d", gdiBefore, gdiAfter, userBefore, userAfter)
	if gdiBefore <= 0 || userBefore <= 0 || gdiAfter > gdiBefore || userAfter > userBefore {
		t.Fatalf("network modal cycles handles grew: GDI %d -> %d USER %d -> %d", gdiBefore, gdiAfter, userBefore, userAfter)
	}

	// 2. 弹窗内选择 SSH 主机并成功应用与持久化（先直接切到 SSH，空 sshRoute 自动选首台）。
	a.proxyURL, a.sshRoute = "", ""
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	h := snapshotOwnedModal(t, d)
	p19ResizeModal(t, d, h, 560, 720)
	d.apiNetworkSetMode("ssh")
	_ = d.modal.winuiWin.Snapshot()
	st := d.modal.networkUI
	if st.draft.sshRoute != "h1" {
		t.Fatalf("auto default sshRoute=%q want h1", st.draft.sshRoute)
	}
	pick := st.sshPickRect
	if pick.Right <= pick.Left {
		t.Fatal("ssh picker rect missing")
	}
	clickOwnedModal(t, d, pick)
	if !d.explorerMenu.open || d.explorerMenu.onChoose == nil {
		t.Fatal("ssh picker did not open host menu")
	}
	chooseHost := d.explorerMenu.onChoose
	chooseHost("route:h2")
	d.closeMenuPopup()
	_ = d.modal.winuiWin.Snapshot()
	if st.draft.sshRoute != "h2" {
		t.Fatalf("picked sshRoute=%q want h2", st.draft.sshRoute)
	}
	// 点击「应用」保存。
	clickOwnedModal(t, d, st.saveRect)
	if d.modal.open {
		t.Fatal("modal did not close after applying SSH network settings")
	}
	specAfter := a.activeRequestSpec()
	if specAfter == nil || a.sshRoute != "h2" || a.proxyURL != "" || specAfter.sshRoute != "h2" || specAfter.proxyURL != "" {
		t.Fatalf("applied state wrong: a.ssh=%q a.proxy=%q spec=%+v", a.sshRoute, a.proxyURL, specAfter)
	}
	persisted, ok := store.GetRequest("r1")
	if !ok {
		t.Fatal("persisted request missing")
	}
	if persisted.SSHHostID != "h2" || persisted.ProxyURL != "" {
		t.Fatalf("persisted network fields wrong: ssh=%q proxy=%q", persisted.SSHHostID, persisted.ProxyURL)
	}
	if persisted.URL != "https://saved.example.com/api" {
		t.Fatalf("unsaved editor URL draft leaked into disk: %q", persisted.URL)
	}
	if a.url != "https://unsaved-draft.example.com/other" {
		t.Fatalf("unsaved editor URL draft overwritten in runtime: %q", a.url)
	}

	// 3. 无 SSH 主机时提示并禁止保存空隧道。
	d.app.ssh.hosts = nil
	a.sshRoute, a.proxyURL = "", ""
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	d.apiNetworkSetMode("ssh")
	d.apiNetworkModalSave()
	if !d.modal.open || d.modal.networkUI.draft.err == "" {
		t.Fatal("SSH save without hosts must keep modal open with error")
	}
}
