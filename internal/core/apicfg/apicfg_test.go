package apicfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
)

func mustOpen(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatalf("打开失败: %v", err)
	}
	return s
}

func TestCollectionAndRequestCRUD(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s := mustOpen(t, path)
	// 集合。
	if err := s.SaveCollection(Collection{Name: "生产巡检"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCollection(Collection{Name: "生产巡检"}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("重名集合应拒绝: %v", err)
	}
	colls := s.ListCollections()
	if len(colls) != 1 || colls[0].Name != "生产巡检" {
		t.Fatalf("集合列表错误: %+v", colls)
	}
	collID := colls[0].ID
	// 请求。
	r := Request{
		CollectionID: collID, Name: "健康检查", Method: MethodGet,
		URL:       "https://{{host}}/health",
		Headers:   []Header{{Key: "Authorization", Value: "Bearer {{token}}", Secret: true}},
		AuthStyle: AuthBearer, CredentialRef: "cred-api-1",
	}
	if err := s.SaveRequest(r); err != nil {
		t.Fatalf("保存请求失败: %v", err)
	}
	reqs := s.ListRequests(collID)
	if len(reqs) != 1 || reqs[0].Method != MethodGet {
		t.Fatalf("请求列表错误: %+v", reqs)
	}
	// 重启恢复。
	reopened := mustOpen(t, path)
	got, ok := reopened.GetRequest(reqs[0].ID)
	if !ok || got.URL != "https://{{host}}/health" || got.CredentialRef != "cred-api-1" {
		t.Fatalf("请求未恢复: %+v", got)
	}
	// 删除非空集合被拒绝。
	if err := reopened.DeleteCollection(collID); !core.IsKind(err, core.ErrState) {
		t.Fatalf("非空集合删除应拒绝: %v", err)
	}
	if err := reopened.DeleteRequest(reqs[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := reopened.DeleteCollection(collID); err != nil {
		t.Fatal(err)
	}
}

func TestEnvironmentAndVariables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s := mustOpen(t, path)
	if err := s.SaveEnvironment(Environment{Name: "生产", Variables: []Variable{
		{Key: "host", Value: "api.example.com"},
		{Key: "token", Value: "", Secret: true, CredentialRef: "cred-token-1"},
	}}); err != nil {
		t.Fatal(err)
	}
	// G23：受保护变量不允许明文；明文变量不允许引用。
	if err := s.SaveEnvironment(Environment{Name: "坏-明文", Variables: []Variable{
		{Key: "token", Value: "plaintext", Secret: true, CredentialRef: "cred-x"},
	}}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("受保护变量明文应拒绝: %v", err)
	}
	if err := s.SaveEnvironment(Environment{Name: "坏-引用", Variables: []Variable{
		{Key: "host", Value: "h", CredentialRef: "cred-x"},
	}}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("明文变量带引用应拒绝: %v", err)
	}
	if err := s.SaveEnvironment(Environment{Name: "生产"}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("重名环境应拒绝: %v", err)
	}
	dup := Environment{Name: "测试", Variables: []Variable{
		{Key: "host", Value: "a"}, {Key: "host", Value: "b"},
	}}
	if err := s.SaveEnvironment(dup); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("重复变量键应拒绝: %v", err)
	}
	envs := s.ListEnvironments()
	if len(envs) != 1 || !envs[0].Has("token") {
		t.Fatalf("环境列表错误: %+v", envs)
	}
	// G23：受保护变量的值不回填（读取恒为空，值在凭据存储中）。
	if v, _ := envs[0].Value("token"); v != "" {
		t.Fatalf("受保护变量不应回填值: %s", v)
	}
	refs := SecretVariableRefs(&envs[0])
	if len(refs) != 1 || refs[0].Key != "token" || refs[0].CredentialRef != "cred-token-1" {
		t.Fatalf("引用列表错误: %+v", refs)
	}
}

func TestUnknownVariableRejected(t *testing.T) {
	env := &Environment{Variables: []Variable{{Key: "host", Value: "api.example.com"}}}
	_, err := ResolveVars("https://{{host}}/{{missing}}/x", env)
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("未知变量应拒绝: %v", err)
	}
	msg := err.(*core.Error).Message
	if strings.Contains(msg, "missing") && strings.Contains(msg, "{{ missing }}") {
		// 报键名 ✓
	} else {
		t.Fatalf("应报变量名: %s", msg)
	}
	// Secret 值不得出现在错误文案中。
	secretEnv := &Environment{Variables: []Variable{{Key: "host", Value: "h"}, {Key: "token", Value: "super-secret-value", Secret: true}}}
	_, err = ResolveVars("https://{{host}}/{{token}}/{{nope}}", secretEnv)
	if err != nil {
		if strings.Contains(err.Error(), "super-secret-value") {
			t.Fatal("错误文案不得包含变量值")
		}
	}
}

func TestFreezeRequest(t *testing.T) {
	env := &Environment{ID: "env-1", Name: "生产", Variables: []Variable{
		{Key: "host", Value: "api.example.com"},
		{Key: "token", Value: "real-token-value", Secret: true},
		{Key: "traceId", Value: "tr-42"},
	}}
	r := Request{
		ID: "req-1", CollectionID: "c1", Name: "检查", Method: MethodPost,
		URL: "https://{{host}}/v1/check?trace={{traceId}}",
		Headers: []Header{
			{Key: "Authorization", Value: "Bearer {{token}}", Secret: true},
			{Key: "X-Trace", Value: "{{traceId}}"},
		},
		Body:      `{"host": "{{host}}"}`,
		AuthStyle: AuthBearer, CredentialRef: "cred-1",
	}
	frozen, err := FreezeRequest(r, env)
	if err != nil {
		t.Fatal(err)
	}
	if frozen.URL != "https://api.example.com/v1/check?trace=tr-42" {
		t.Fatalf("URL 未解析: %s", frozen.URL)
	}
	if frozen.Headers[0].Value != "Bearer real-token-value" {
		t.Fatalf("头变量未解析: %+v", frozen.Headers[0])
	}
	if frozen.Body != `{"host": "api.example.com"}` {
		t.Fatalf("正文未解析: %s", frozen.Body)
	}
	if frozen.EnvironmentName != "生产" || frozen.EnvironmentID != "env-1" {
		t.Fatalf("环境未冻结: %+v", frozen)
	}
	// 环境切换：同一请求解析出不同值。
	testEnv := &Environment{ID: "env-2", Name: "测试", Variables: []Variable{
		{Key: "host", Value: "test.example.com"}, {Key: "token", Value: "t"}, {Key: "traceId", Value: "9"},
	}}
	frozen2, err := FreezeRequest(r, testEnv)
	if err != nil {
		t.Fatal(err)
	}
	if frozen2.URL != "https://test.example.com/v1/check?trace=9" || frozen2.EnvironmentName != "测试" {
		t.Fatalf("环境切换未生效: %+v", frozen2)
	}
	// 冻结快照与原请求隔离：修改原请求不影响已冻结值。
	r.URL = "changed"
	if frozen.URL != "https://api.example.com/v1/check?trace=tr-42" {
		t.Fatal("冻结值不应随原请求变化")
	}
}

func TestRequestValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s := mustOpen(t, path)
	if err := s.SaveCollection(Collection{Name: "默认"}); err != nil {
		t.Fatal(err)
	}
	collID := s.ListCollections()[0].ID
	cases := []Request{
		{CollectionID: collID, Method: MethodGet, URL: "https://x"},                                    // 无名称
		{CollectionID: collID, Name: "n", Method: "BREW", URL: "https://x"},                            // 坏方法
		{CollectionID: collID, Name: "n", Method: MethodGet},                                           // 无 URL
		{Name: "n", Method: MethodGet, URL: "https://x"},                                               // 无集合
		{CollectionID: collID, Name: "n", Method: MethodPost, URL: "https://x", AuthStyle: AuthBearer}, // 缺凭据引用
	}
	for i, r := range cases {
		if err := s.SaveRequest(r); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("用例 %d 应拒绝: %v", i, err)
		}
	}
	// 未知变量在环境校验下拒绝。
	if err := s.SaveEnvironment(Environment{Name: "E"}); err != nil {
		t.Fatal(err)
	}
	envID := s.ListEnvironments()[0].ID
	if err := s.ValidateRequest(Request{CollectionID: collID, Name: "n", Method: MethodGet, URL: "{{missing}}"}, envID); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("未知变量应拒绝: %v", err)
	}
	// 集合内重名请求。
	if err := s.SaveRequest(Request{CollectionID: collID, Name: "同", Method: MethodGet, URL: "https://a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRequest(Request{CollectionID: collID, Name: "同", Method: MethodGet, URL: "https://b"}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("集合内重名应拒绝: %v", err)
	}
}

func TestCorruptAndUnknownVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api.json")
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(path)
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("损坏文件应拒绝: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"version": 9}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = Open(path)
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("未知版本应拒绝: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != `{"version": 9}` {
		t.Fatal("拒绝后文件不应改动")
	}
}

func TestFailedWriteKeepsOldSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s := mustOpen(t, path)
	if err := s.SaveCollection(Collection{Name: "原集合"}); err != nil {
		t.Fatal(err)
	}
	s.replaceFile = func(from, to string) error { return errInjected }
	err := s.SaveCollection(Collection{Name: "新集合"})
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("写失败应返回 storage: %v", err)
	}
	if len(s.ListCollections()) != 1 || s.ListCollections()[0].Name != "原集合" {
		t.Fatal("内存应回滚")
	}
}

var errInjected = &injectedError{}

type injectedError struct{}

func (*injectedError) Error() string { return "inject: rename denied" }
