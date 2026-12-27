package workspace

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func FuzzSnapshotURLAndSecretRedaction(f *testing.F) {
	f.Add(`pa@ss:word`, `q-secret&"=`)
	f.Add(`含汉字密码"`, `值 with spaces`)
	f.Add("\x00pass", "\x00qval")
	f.Add("", "")

	f.Fuzz(func(t *testing.T, pass, qval string) {
		if len(pass) > 16<<10 {
			pass = pass[:16<<10]
		}
		if len(qval) > 16<<10 {
			qval = qval[:16<<10]
		}
		u := &url.URL{Scheme: "https", User: url.UserPassword("u", pass), Host: "api.example.com:8443", Path: "/v1/resource"}
		rawURL := u.String() + "?secret=" + url.QueryEscape(qval) + "#fragSecretValue"
		out, queryDropped, userinfoRemoved := SanitizeURLTemplate(rawURL)
		if !queryDropped || !userinfoRemoved || strings.ContainsAny(out, "?#") {
			t.Fatalf("URL template flags/segments wrong: out=%q q=%v u=%v", out, queryDropped, userinfoRemoved)
		}
		// 查询串与片段整体被移除，且路径固定不含 @ / 片段标记，无子串误报风险。
		if strings.Contains(out, "fragSecretValue") || strings.Contains(out, "@") {
			t.Fatalf("query/fragment/userinfo leaked in snapshot URL: %q", out)
		}

		// 完整 Snapshot：把模糊秘密写入 URL、请求头、正文与普通/受保护环境变量，断言包内绝不出现。
		dir := t.TempDir()
		bodySecret := "body-secret-" + qval
		headerSecret := "header-secret-" + qval
		envSecret := "env-secret-" + qval
		apiEnv := map[string]any{
			"version": 2,
			"environments": []map[string]any{
				{"id": "env1", "name": "fuzz", "variables": []map[string]any{
					{"key": "plain", "value": envSecret, "secret": false},
					{"key": "sec", "value": envSecret, "secret": true, "credentialRef": "cred://fuzz/sec"},
				}},
			},
			"requests": []map[string]any{
				{"id": "req-1", "name": "fuzz-req", "method": "POST", "url": rawURL,
					"headers": []map[string]any{{"key": "Authorization", "value": headerSecret, "secret": true}},
					"body":    bodySecret, "timeoutSec": 5},
			},
		}
		if err := writeJSON(filepath.Join(dir, APIFile), apiEnv); err != nil {
			t.Fatal(err)
		}
		// 放置带独特秘密标记的 credentials.json，验证快照绝不读取凭据库文件。
		if err := os.WriteFile(filepath.Join(dir, CredFileName), []byte(`{"password":"cred-store-marker-918273"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		pkg, err := Snapshot(dir)
		if err != nil {
			t.Fatalf("Snapshot failed on valid fuzzed strings: %v", err)
		}
		if pkg.Manifest.PackageDigest == "" || pkg.Manifest.PackageDigest != PackageDigest(pkg) {
			t.Fatal("snapshot digest mismatch")
		}
		j, err := json.Marshal(pkg)
		if err != nil {
			t.Fatal(err)
		}
		text := string(j)
		for _, leak := range []string{"cred-store-marker-918273", "fragSecretValue"} {
			if strings.Contains(text, leak) {
				t.Fatalf("snapshot leaked %q", leak)
			}
		}
		if qval != "" {
			// 非 URL 编码形态直接进入 header/body/env 的秘密绝不能出现。
			if strings.Contains(text, bodySecret) || strings.Contains(text, headerSecret) || strings.Contains(text, envSecret) {
				t.Fatal("snapshot leaked header/body/env secret values")
			}
		}
	})
}

func FuzzSnapshotMalformedAPIFile(f *testing.F) {
	f.Add(`{"version":2,"requests":[{"id":"r1","url":"http://h/?a=1"}]}`)
	f.Add(`{"version":999,"requests":"not-an-array"}`)
	f.Add(`{"version":2,"requests":[{"id":"dup"},{"id":"dup"}]}`)
	f.Add("\x00\xff{ broken json \x00")
	f.Add(strings.Repeat("{\"k\":\"v\"},", 2048))

	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 2<<20 {
			raw = raw[:2<<20]
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, APIFile), []byte(raw), 0o600); err != nil {
			t.Skip(err)
		}
		credMarker := "cred-store-marker-918273"
		_ = os.WriteFile(filepath.Join(dir, CredFileName), []byte(credMarker), 0o600)
		pkg, err := Snapshot(dir)
		if err != nil {
			if strings.Contains(err.Error(), credMarker) {
				t.Fatal("error message leaked credentials.json marker")
			}
			return
		}
		j, mErr := json.Marshal(pkg)
		if mErr != nil {
			t.Fatal(mErr)
		}
		if strings.Contains(string(j), credMarker) {
			t.Fatal("snapshot package leaked credentials.json marker")
		}
		if pkg.Manifest.PackageDigest != PackageDigest(pkg) {
			t.Fatal("snapshot package digest mismatch")
		}
	})
}

func TestSanitizeURLTemplateAtAndFragmentLeak(t *testing.T) {
	for _, raw := range []string{
		"ssh://user:p@ssword@host.example:22/home?token=abc#fragSecret",
		"https://user:p@ssword@example.com:badport/p#fragSecret",
	} {
		out, _, uRemoved := SanitizeURLTemplate(raw)
		if !uRemoved || strings.Contains(out, "ssword") || strings.Contains(out, "fragSecret") {
			t.Fatalf("SanitizeURLTemplate(%q) leaked userinfo/fragment: %q", raw, out)
		}
	}
	// 模板变量与路径中 @ 不受影响。
	out, qDrop, uRemoved := SanitizeURLTemplate("{{base}}/users/@me/posts?x=1#top")
	if out != "{{base}}/users/@me/posts" || !qDrop || uRemoved {
		t.Fatalf("template URL with @ in path mishandled: out=%q q=%v u=%v", out, qDrop, uRemoved)
	}
}
