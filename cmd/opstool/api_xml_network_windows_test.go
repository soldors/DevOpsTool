package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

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
	d := apiUXWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{{id: "r1", name: "请求"}}}}
	a.activeColl, a.activeReq = 0, 0
	d.modal.network = &apiNetworkForm{mode: "proxy", proxyURL: "http://user:pass@127.0.0.1:7890", insecureTLS: true}
	d.apiNetworkModalSave()
	if d.modal.network.err == "" {
		t.Fatal("embedded proxy credentials must be rejected by modal")
	}
	d.modal.network.proxyURL = "socks5://{{proxy_addr}}"
	d.modal.network.insecureTLS = true
	d.apiNetworkModalSave()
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
	d.modal.network = &apiNetworkForm{mode: "ssh", sshRoute: "ssh-1"}
	d.apiNetworkModalSave()
	if a.proxyURL != "" || a.sshRoute != "ssh-1" || a.insecureTLS {
		t.Fatalf("SSH mode must clear proxy: %+v", a)
	}
	if got := apiNetworkExportLabel(a); !strings.Contains(got, "ssh-1") {
		t.Fatalf("export label=%q", got)
	}
}

func TestAPINetworkModalLayoutAndPaint(t *testing.T) {
	d := apiUXWindow(t)
	d.modal.open = true
	d.modal.kind = modalAPINetwork
	d.modal.width, d.modal.height = d.px(apiNetModalWidth), d.px(apiNetModalHeight)
	d.modal.network = &apiNetworkForm{mode: "proxy", proxyURL: "http://127.0.0.1:7890", insecureTLS: true}
	d.modal.networkUI = &apiNetworkModalState{}
	d.modal.connSegRects = map[string][]wapi.RECT{}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		t.Fatal("screen DC unavailable")
	}
	defer freeDC(0, screen)
	var buffer paintBuffer
	if !buffer.prepare(screen, d.px(apiNetModalWidth), d.px(apiNetModalHeight)) {
		t.Fatal("offscreen GDI buffer unavailable")
	}
	defer buffer.release()
	d.paintAPINetworkModal(buffer.dc, box(0, 0, d.px(apiNetModalWidth), d.px(apiNetModalHeight)))
	ui := d.modal.networkUI
	if ui.saveRect.Right <= ui.saveRect.Left || ui.cancelRect.Right <= ui.cancelRect.Left || ui.insecureRect.Bottom <= ui.insecureRect.Top {
		t.Fatalf("network modal layout incomplete: %+v", ui)
	}
	// 点击 TLS 开关可切换。
	before := d.modal.network.insecureTLS
	if !d.apiNetworkModalClick((ui.insecureRect.Left+ui.insecureRect.Right)/2, (ui.insecureRect.Top+ui.insecureRect.Bottom)/2) {
		t.Fatal("TLS toggle hit not registered")
	}
	if d.modal.network.insecureTLS == before {
		t.Fatal("TLS toggle did not change draft")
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

	gdiWarm := func() {
		buf := testOffscreenSurface(t, max(d.modal.width, d.modal.height))
		d.paintAPINetworkModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	}
	// 预热一个完整打开/关闭周期，排除共享 GDI 缓存分配。
	a.proxyURL, a.sshRoute = "", ""
	d.openAPINetworkModal()
	d.closeModal()

	// 1. 三种初始态的首帧 proxyEdit 显隐。
	for _, mode := range []string{"direct", "ssh", "proxy"} {
		switch mode {
		case "proxy":
			a.proxyURL, a.sshRoute = "http://127.0.0.1:7890", ""
		case "ssh":
			a.proxyURL, a.sshRoute = "", "h1"
		default:
			a.proxyURL, a.sshRoute = "", ""
		}
		d.openAPINetworkModal()
		if !d.modal.open || d.modal.network == nil || d.modal.network.mode != mode {
			t.Fatalf("modal open/mode mismatch for %q: %+v", mode, d.modal.network)
		}
		edit := d.modal.networkUI.proxyEdit
		if edit == 0 {
			t.Fatalf("proxyEdit not created for %q", mode)
		}
		vis := wapi.IsWindowVisible(edit)
		if vis != (mode == "proxy") {
			t.Fatalf("mode %q proxyEdit visible=%v want %v", mode, vis, mode == "proxy")
		}
		gdiWarm()
		d.closeModal()
	}
	cycle := func() {
		a.proxyURL, a.sshRoute = "", ""
		d.openAPINetworkModal()
		d.apiNetworkSetMode("proxy")
		d.apiNetworkSetMode("ssh")
		d.closeModal()
	}
	warmAPIEditCycles(cycle)
	flushIconGDI.Call()
	gdiBefore := gdiHandleCount()
	for range 6 {
		cycle()
	}
	flushIconGDI.Call()
	gdiAfter := gdiHandleCount()
	t.Logf("network modal GDI before=%d after=%d", gdiBefore, gdiAfter)
	if gdiAfter > gdiBefore {
		t.Fatalf("network modal cycles GDI growth: before=%d after=%d", gdiBefore, gdiAfter)
	}

	// 2. 弹窗内选择 SSH 主机并成功应用与持久化（先直接切到 SSH，空 sshRoute 自动选首台）。
	a.proxyURL, a.sshRoute = "", ""
	d.openAPINetworkModal()
	d.apiNetworkSetMode("ssh")
	f := d.modal.network
	if f.sshRoute != "h1" {
		t.Fatalf("auto default sshRoute=%q want h1", f.sshRoute)
	}
	buf := testOffscreenSurface(t, max(d.modal.width, d.modal.height))
	d.paintAPINetworkModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	pick := d.modal.networkUI.sshPickRect
	if pick.Right <= pick.Left {
		t.Fatal("ssh picker rect missing")
	}
	px, py := (pick.Left+pick.Right)/2, (pick.Top+pick.Bottom)/2
	if !d.apiNetworkModalClick(px, py) {
		t.Fatal("clicking ssh picker did not handle click")
	}
	if !d.explorerMenu.open || d.explorerMenu.onChoose == nil {
		t.Fatal("ssh picker did not open host menu")
	}
	chooseHost := d.explorerMenu.onChoose
	chooseHost("route:h2")
	d.closeMenuPopup()
	if f.sshRoute != "h2" {
		t.Fatalf("picked sshRoute=%q want h2", f.sshRoute)
	}
	// 点击「应用」保存。
	saveR := d.modal.networkUI.saveRect
	if !d.apiNetworkModalClick((saveR.Left+saveR.Right)/2, (saveR.Top+saveR.Bottom)/2) {
		t.Fatal("save button click not handled")
	}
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

	// 3. 无 SSH 主机时提示并禁止保存空隧道。
	d.app.ssh.hosts = nil
	a.sshRoute, a.proxyURL = "", ""
	d.openAPINetworkModal()
	d.apiNetworkSetMode("ssh")
	d.apiNetworkModalSave()
	if !d.modal.open || d.modal.network.err == "" {
		t.Fatal("SSH save without hosts must keep modal open with error")
	}
}
