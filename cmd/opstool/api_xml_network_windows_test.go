package main

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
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
