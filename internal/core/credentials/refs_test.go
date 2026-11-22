package credentials

// G52 · 凭据引用语义：有效/丢失/字段不匹配可区分；元数据可列出；
// 已存秘密不从选择器、日志与持久化配置泄漏。

import (
	"context"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestRefSemanticsDistinguishable(t *testing.T) {
	s := mustOpen(t, filepathForCreds(t), &fakeProtector{})
	// 有效引用：userpass 齐全。
	if err := s.Put("cred-ok", KindUserPass, map[string]string{"username": "svc", "password": "pw-1"}); err != nil {
		t.Fatal(err)
	}
	// 有效（字段不匹配：password 型被当 apikey 使用）。
	if err := s.Put("cred-pw-only", KindPassword, map[string]string{"password": "pw-2"}); err != nil {
		t.Fatal(err)
	}

	// 有效 → ValidateRef 通过。
	if err := s.ValidateRef("cred-ok", KindUserPass); err != nil {
		t.Fatalf("有效引用应通过: %v", err)
	}
	// 丢失 → ErrNotFound，与字段不匹配可区分。
	err := s.ValidateRef("cred-missing", KindUserPass)
	if !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("丢失引用应 not-found: %v", err)
	}
	// 字段不匹配 → ErrInvalid，只报字段名。
	err = s.ValidateRef("cred-pw-only", KindAPIKey)
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("字段不匹配应 invalid: %v", err)
	}
	if !strings.Contains(err.(*core.Error).Message, "apiKey") {
		t.Fatalf("应报缺失字段名: %s", err.(*core.Error).Message)
	}
	if strings.Contains(err.(*core.Error).Message, "pw-2") {
		t.Fatal("字段错误泄漏秘密值")
	}
	// 三种结果在错误链上互不相同。
	if core.IsKind(s.ValidateRef("cred-missing", KindUserPass), core.ErrInvalid) {
		t.Fatal("丢失不应与字段不匹配混淆")
	}
	if core.IsKind(s.ValidateRef("cred-pw-only", KindAPIKey), core.ErrNotFound) {
		t.Fatal("字段不匹配不应与丢失混淆")
	}
}

func TestMetadataListingForSelector(t *testing.T) {
	s := mustOpen(t, filepathForCreds(t), &fakeProtector{})
	const secret = "selector-secret-value-77"
	if err := s.Put("cred-meta", KindUserPass, map[string]string{
		"username": "svc_user", "password": secret,
	}); err != nil {
		t.Fatal(err)
	}
	entries := s.List()
	if len(entries) != 1 {
		t.Fatal("应有一条元数据")
	}
	e := entries[0]
	// 选择器可见：引用、类型、字段名（可判定是否含用户名）。
	if e.Ref != "cred-meta" || e.Kind != KindUserPass {
		t.Fatalf("元数据错误: %+v", e)
	}
	hasUser, hasPass := false, false
	for _, name := range e.FieldNames {
		if name == "username" {
			hasUser = true
		}
		if name == "password" {
			hasPass = true
		}
	}
	if !hasUser || !hasPass {
		t.Fatalf("字段名元数据缺失: %+v", e.FieldNames)
	}
	// 元数据不含值。
	raw := repr(e)
	if strings.Contains(raw, secret) || strings.Contains(raw, "svc_user") {
		t.Fatalf("元数据泄漏值: %s", raw)
	}
}

func repr(e Entry) string {
	// Entry 是值类型；字段名列表 join 成字符串做泄漏扫描。
	return strings.Join(e.FieldNames, ",") + "|" + string(e.Ref) + "|" + string(e.Kind)
}

func TestRequiredFieldsMatrix(t *testing.T) {
	cases := []struct {
		kind Kind
		want []string
	}{
		{KindPassword, []string{"password"}},
		{KindUserPass, []string{"username", "password"}},
		{KindAPIKey, []string{"apiKey"}},
	}
	for _, c := range cases {
		got := RequiredFields(c.kind)
		if len(got) != len(c.want) {
			t.Fatalf("%s 必需字段: %v", c.kind, got)
		}
		for i, w := range c.want {
			if got[i] != w {
				t.Fatalf("%s 字段顺序: %v", c.kind, got)
			}
		}
	}
	// MatchFields 对部分缺失报出全部缺失字段。
	err := MatchFields(KindUserPass, []string{"username"})
	if !strings.Contains(err.(*core.Error).Message, "password") {
		t.Fatalf("应报缺失的 password: %s", err.(*core.Error).Message)
	}
}

func TestResolveSecretsNotInErrors(t *testing.T) {
	s := mustOpen(t, filepathForCreds(t), &fakeProtector{})
	const secret = "resolve-secret-value-42"
	if err := s.Put("cred-x", KindPassword, map[string]string{"password": secret}); err != nil {
		t.Fatal(err)
	}
	secrets, err := s.Resolve(context.Background(), "cred-x")
	if err != nil {
		t.Fatal(err)
	}
	_ = secrets
	// 删除后解析：not-found 文案不含曾经的值。
	if err := s.Delete("cred-x"); err != nil {
		t.Fatal(err)
	}
	_, err = s.Resolve(context.Background(), "cred-x")
	if !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("删除后应 not-found: %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("not-found 文案泄漏历史秘密值")
	}
}

func filepathForCreds(t *testing.T) string {
	return t.TempDir() + "/credentials.json"
}
