package apicfg

import (
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
)

// G24 · 冻结快照隔离、替换后校验、测试不输出秘密。

func TestFrozenSnapshotImmuneToTemplateChange(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "api.json"))
	if err := s.SaveCollection(Collection{Name: "C"}); err != nil {
		t.Fatal(err)
	}
	collID := s.ListCollections()[0].ID
	if err := s.SaveEnvironment(Environment{ID: "env-1", Name: "E", Variables: []Variable{
		{Key: "host", Value: "origin-host"},
	}}); err != nil {
		t.Fatal(err)
	}
	req := Request{CollectionID: collID, Name: "R", Method: MethodGet, URL: "https://{{host}}/v1"}
	if err := s.SaveRequest(req); err != nil {
		t.Fatal(err)
	}
	req.ID = s.ListRequests(collID)[0].ID
	env, _ := s.GetEnvironment("env-1")
	_ = env
	frozen, err := FreezeRequest(req, &env)
	if err != nil {
		t.Fatal(err)
	}
	if frozen.FrozenAt.IsZero() {
		t.Fatal("快照缺少冻结时刻")
	}
	// 发送后修改模板与环境：已冻结快照不变。
	if err := s.SaveEnvironment(Environment{ID: "env-1", Name: "E", Variables: []Variable{
		{Key: "host", Value: "changed-host"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRequest(Request{ID: req.ID, CollectionID: collID, Name: "R", Method: MethodPost, URL: "https://{{host}}/v9"}); err != nil {
		t.Fatal(err)
	}
	if frozen.URL != "https://origin-host/v1" || frozen.Method != MethodGet {
		t.Fatalf("已冻结快照被模板变化影响: %+v", frozen)
	}
	envAfter, _ := s.GetEnvironment("env-1")
	frozen2, _ := FreezeRequest(s.ListRequests(collID)[0], &envAfter)
	if frozen2.URL != "https://changed-host/v9" {
		t.Fatalf("新冻结应使用新模板: %s", frozen2.URL)
	}
}

func TestPostSubstitutionValidation(t *testing.T) {
	cases := []struct {
		name   string
		frozen FrozenRequest
	}{
		{"变量替换出空主机", FrozenRequest{Method: MethodGet, URL: "https:///path"}},
		{"替换出非法方案", FrozenRequest{Method: MethodGet, URL: "javascript:alert(1)"}},
		{"内嵌用户信息", FrozenRequest{Method: MethodGet, URL: "https://user:pass@host/path"}},
		{"头注入换行", FrozenRequest{Method: MethodGet, URL: "https://h",
			Headers: []Header{{Key: "X-A", Value: "v\r\nX-Evil: 1"}}}},
		{"头键空格", FrozenRequest{Method: MethodGet, URL: "https://h",
			Headers: []Header{{Key: "Bad Key", Value: "v"}}}},
		{"头键冒号", FrozenRequest{Method: MethodGet, URL: "https://h",
			Headers: []Header{{Key: "Bad:Key", Value: "v"}}}},
		{"头键控制字符", FrozenRequest{Method: MethodGet, URL: "https://h",
			Headers: []Header{{Key: "Bad\x01Key", Value: "v"}}}},
	}
	for _, c := range cases {
		if err := ValidateFrozen(c.frozen); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("用例 %s 应拒绝: %v", c.name, err)
		}
	}
	// 合法形态通过：含 Tab 与空格的值、标准 token 键。
	ok := FrozenRequest{Method: MethodGet, URL: "https://host/path",
		Headers: []Header{{Key: "X-Trace", Value: "a b\tc"}}}
	if err := ValidateFrozen(ok); err != nil {
		t.Fatalf("合法快照不应拒绝: %v", err)
	}
}

func TestSubstitutionThenValidateChain(t *testing.T) {
	// 变量替换出恶意头值 → 替换后校验拦截。
	env := &Environment{Variables: []Variable{{Key: "trace", Value: "ok"}, {Key: "evil", Value: "x\r\nInjected: 1"}}}
	frozen, err := FreezeRequest(Request{Method: MethodGet, URL: "https://h",
		Headers: []Header{{Key: "X-Trace", Value: "{{trace}}"}, {Key: "X-Evil", Value: "{{evil}}"}}},
		env)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateFrozen(frozen); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("替换后的注入头应被拦截: %v", err)
	}
}

func TestFreezeErrorsNeverContainSecrets(t *testing.T) {
	const secret = "super-secret-value-xyz"
	env := &Environment{Variables: []Variable{
		{Key: "token", Secret: true, CredentialRef: "cred-1"},
		{Key: "host", Value: "h"},
	}}
	// 收集冻结路径上可能产生的全部错误文案，扫描秘密值。
	collect := map[string]bool{}
	_, err := FreezeRequest(Request{Method: MethodGet, URL: "https://{{host}}/{{token}}"}, env)
	if err != nil {
		collect[err.Error()] = true
	}
	_, err = FreezeRequestSecrets(Request{Method: MethodGet, URL: "https://{{host}}/{{token}}/{{missing}}"},
		env, map[string]string{"token": secret})
	if err != nil {
		collect[err.Error()] = true
	}
	_, err = FreezeRequestSecrets(Request{Method: MethodGet, URL: "https://{{host}}/{{token}}"},
		env, map[string]string{}) // 缺少解析结果
	if err != nil {
		collect[err.Error()] = true
	}
	for msg := range collect {
		if strings.Contains(msg, secret) {
			t.Fatalf("错误文案包含秘密: %s", msg)
		}
	}
}
