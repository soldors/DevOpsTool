package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core/apicfg"
)

func TestAPIEnvBulkEditPreservesSecretVars(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "env1", name: "测试环境", vars: []apiVar{
		{key: "base", value: "http://old"},
		{key: "obsolete", value: "old"},
		{key: "token", value: "", secret: true, credRef: "cred-token-1"},
	}}}
	a.activeEnv = 0
	orig := append([]apiVar(nil), a.environments[0].vars...)

	vars, err := parseBulkEnvText("# 注释\nbase=https://new\nkeep=a=b=c\n\n")
	if err != nil || len(vars) != 2 || vars[1].Value != "a=b=c" {
		t.Fatalf("parseBulkEnvText valid: %+v %v", vars, err)
	}
	if _, err := parseBulkEnvText("1BAD=x"); err == nil || !strings.Contains(err.Error(), "第 1 行") {
		t.Fatalf("invalid key error=%v", err)
	}
	if _, err := parseBulkEnvText("a=1\na=2"); err == nil || !strings.Contains(err.Error(), "第 2 行") {
		t.Fatalf("duplicate key error=%v", err)
	}
	if err := d.applyBulkEnvText("env1", "broken\nother=1"); err == nil {
		t.Fatal("invalid bulk text was accepted")
	}
	if a.environments[0].vars[0].value != orig[0].value || len(a.environments[0].vars) != len(orig) {
		t.Fatal("invalid bulk text changed state")
	}
	if err := d.applyBulkEnvText("env1", "base=https://new\nadded=yes\n"); err != nil {
		t.Fatal(err)
	}
	got := a.environments[0].vars
	var token *apiVar
	for i := range got {
		if got[i].key == "token" {
			token = &got[i]
		}
	}
	if token == nil || !token.secret || token.credRef != "cred-token-1" || token.value != "" {
		t.Fatalf("secret variable not preserved: %+v, all=%+v", token, got)
	}
	keys := map[string]string{}
	for _, v := range got {
		keys[v.key] = v.value
	}
	if keys["base"] != "https://new" || keys["added"] != "yes" {
		t.Fatalf("ordinary vars not updated: %v", keys)
	}
	if _, found := keys["obsolete"]; found {
		t.Fatal("obsolete ordinary variable was not removed")
	}
	if err := d.applyBulkEnvText("env1", "token=steal"); err == nil {
		t.Fatal("bulk edit allowed overriding protected key")
	}

	// Persisted store path retains CredentialRef as well.
	store, err := apicfg.Open(filepath.Join(t.TempDir(), "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveEnvironment(apicfg.Environment{ID: "env2", Name: "store-env", Variables: []apicfg.Variable{
		{Key: "x", Value: "1"}, {Key: "sec", Secret: true, CredentialRef: "cred-sec-9"},
	}}); err != nil {
		t.Fatal(err)
	}
	e, _ := store.GetEnvironment("env2")
	d.app.api.environments = []apiEnvironment{environmentView(e)}
	d.app.api.activeEnv = 0
	d.app.api.liveMode = true
	d.live = &liveWorkbench{api: &apiLive{store: store}}
	if err := d.applyBulkEnvText("env2", "x=2\ny=3"); err != nil {
		t.Fatal(err)
	}
	saved, _ := store.GetEnvironment("env2")
	hasSecret := false
	for _, v := range saved.Variables {
		if v.Key == "sec" && v.Secret && v.CredentialRef == "cred-sec-9" {
			hasSecret = true
		}
	}
	if !hasSecret {
		t.Fatalf("stored protected variable lost CredentialRef: %+v", saved.Variables)
	}
}

func TestAPIBinaryResponseCardAndSaveAs(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.sent = true
	raw := []byte("%PDF-1.7\nfake pdf bytes\x00\x01\x02")
	a.response = &apiResponse{status: "200 OK", code: 200, body: "二进制响应 · application/pdf", isBinary: true,
		contentType: "application/pdf", suggestedFilename: "report.pdf", size: len(raw), raw: raw}
	d.hits.reset()
	area := box(0, 0, d.px(1200), d.px(760))
	surface := testOffscreenSurface(t, d.px(1200))
	d.paintAPIResponse(surface.dc, area)
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "api-binary-save" && h.label == "另存为…" {
			found = true
		}
	}
	if !found {
		t.Fatal("binary response card has no 另存为… hit")
	}
	target := filepath.Join(t.TempDir(), "saved.pdf")
	d.exportDialogTarget = func(_, _ string) string { return target }
	if !d.saveAPIBinaryResponse() {
		t.Fatal("saveAPIBinaryResponse failed")
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("saved file differs: err=%v len=%d", err, len(got))
	}
	held := a.response
	d.dropAPIResponse(a, true)
	if a.response != nil || held.raw != nil {
		t.Fatal("binary raw buffer not cleared after response release")
	}
	// Truncated binary: card is warning-only and save refuses.
	a.response = &apiResponse{isBinary: true, contentType: "application/pdf", truncate: true, size: 999, body: "二进制响应"}
	d.hits.reset()
	d.paintAPIResponse(surface.dc, area)
	for _, h := range d.hits.regions {
		if h.action.kind == "api-binary-save" {
			t.Fatal("truncated binary card must not expose save button")
		}
	}
	surface.release()
}

func TestAPIBatchReportMarkdownEscaping(t *testing.T) {
	r := apiRunReport{label: "Orders | 集\n合", start: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), end: time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC), rows: []apiRunRow{
		{name: "GET /a|b\nname", status: "成功", code: 200, passed: 2, checks: 3, elapsed: 100 * time.Millisecond},
		{name: "POST /fail", status: "失败", code: 500, passed: 0, checks: 1, elapsed: 300 * time.Millisecond, reason: "失败|原因\n第二行"},
		{name: "SKIP", status: "跳过"},
	}}
	md := r.markdown()
	for _, want := range []string{"# API 批量运行报告", "执行时间", "通过 1", "失败 1", "跳过 1", "P95", "| 请求名 | 状态 | HTTP 状态码 | 断言通过数 | 耗时 | 失败原因 |", "<br>", "\\|"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q: %s", want, md)
		}
	}
	if strings.Contains(md, "a|b") && !strings.Contains(md, "a\\|b") {
		t.Fatal("pipe not escaped")
	}
	for _, secret := range []string{"Authorization", "Bearer ", "password"} {
		if strings.Contains(md, secret) {
			t.Fatal("report unexpectedly contains credential field")
		}
	}
}

func TestAPINetworkModalMTLSAndRedirectGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.app.api.noFollowRedirects = true
	d.app.api.clientCertPath = `C:\certs\client.crt`
	d.app.api.clientKeyPath = `C:\certs\client.key`
	d.app.api.clientKeyPassRef = "cred://api/keypass"
	d.openAPINetworkModal()
	if d.modal.kind != modalAPINetwork || !d.modal.open {
		t.Fatal("mTLS-aware network modal did not open")
	}
	if d.modal.network == nil || !d.modal.network.noFollowRedirects || d.modal.network.clientCertPath != d.app.api.clientCertPath {
		t.Fatalf("modal draft missing mTLS/no-follow: %+v", d.modal.network)
	}
	if d.modal.networkUI.certEdit == 0 || d.modal.networkUI.keyEdit == 0 || d.modal.networkUI.passEdit == 0 {
		t.Fatal("mTLS native edit fields missing")
	}
	d.closeModal()
	for i := 0; i < 2; i++ {
		d.openAPINetworkModal()
		d.closeModal()
	}
	runtime.GC()
	before := gdiHandleCount()
	for i := 0; i < 3; i++ {
		d.openAPINetworkModal()
		if d.modal.kind != modalAPINetwork || !d.modal.open || d.modal.networkUI.certEdit == 0 {
			t.Fatalf("cycle %d mTLS modal missing", i)
		}
		d.closeModal()
	}
	runtime.GC()
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("API network mTLS modal GDI grew: before=%d after=%d", before, after)
	}
	t.Logf("API network mTLS modal 3 cycles GDI before=%d after=%d", before, after)
}
