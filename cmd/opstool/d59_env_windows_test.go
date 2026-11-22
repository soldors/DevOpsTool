package main

// D59 · 环境变量与旧数据迁移回归测试。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/credentials"
)

// testProtector 是不依赖 DPAPI 的确定性测试保护器。
type testProtector struct{}

func (testProtector) Protect(b []byte) ([]byte, error) {
	out := make([]byte, len(b)+1)
	out[0] = 0x7e
	copy(out[1:], b)
	return out, nil
}
func (testProtector) Unprotect(b []byte) ([]byte, error) {
	if len(b) == 0 || b[0] != 0x7e {
		return nil, core.NewError(core.ErrPermission, "test", "bad blob", nil)
	}
	return b[1:], nil
}

// writeLegacyV1 写一个 version=1、含明文 Secret 变量的配置样本。
func writeLegacyV1(t *testing.T, path string) {
	t.Helper()
	data := `{"version":1,"collections":[],"environments":[{"id":"env-legacy",` +
		`"name":"旧环境","variables":[{"key":"host","value":"http://legacy.local"},` +
		`{"key":"token","value":"plaintext-secret-value","secret":true}]}],"requests":[]}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestD59(t *testing.T) {
	dir := t.TempDir()
	creds, err := credentials.Open(filepath.Join(dir, "creds.json"), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	// 构造 v1 明文秘密样本，重开后应推迟迁移。
	writeLegacyV1(t, filepath.Join(dir, "api.json"))
	cfg2, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if pending := cfg2.PendingLegacySecrets(); len(pending) == 0 {
		t.Fatal("expected pending legacy secrets after reopen")
	}
	// 环境变量视图：公开可预览、受保护遮蔽、缺失标记。
	views := buildEnvVarViews(&apiEnvironment{id: "e1", name: "生产", vars: []apiVar{
		{key: "host", value: "api.example.com"},
		{key: "token", credRef: "cred://env/e1/token", secret: true},
		{key: "port", value: "", secret: false},
	}}, []string{"port"})
	if views[0].shown != "api.example.com" {
		t.Fatalf("public var not previewable: %q", views[0].shown)
	}
	if views[1].shown == "cred://env/e1/token" || views[1].shown == "" {
		t.Fatalf("secret var not masked: %q", views[1].shown)
	}
	if !views[1].secret || !views[1].hasRef {
		t.Fatal("secret var flags wrong")
	}
	if !views[2].missing {
		t.Fatal("missing var not flagged")
	}

	// 迁移失败可重试：第一次 storeSecret 返回错误。
	fail := true
	_, err = cfg2.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		if fail {
			return core.NewError(core.ErrStorage, "test", "模拟迁移失败", nil)
		}
		return creds.Put(ref, credentials.KindAPIKey, map[string]string{key: value})
	})
	if err == nil {
		t.Fatal("expected migration failure")
	}
	if len(cfg2.PendingLegacySecrets()) == 0 {
		t.Fatal("failed migration must keep pending secrets (retryable)")
	}
	// 重试成功。
	fail = false
	n, err := cfg2.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return creds.Put(ref, credentials.KindAPIKey, map[string]string{key: value})
	})
	if err != nil {
		t.Fatalf("retry migration failed: %v", err)
	}
	if n == 0 {
		t.Fatal("migrated count zero")
	}
	if len(cfg2.PendingLegacySecrets()) != 0 {
		t.Fatal("pending not cleared after success")
	}
	envs := cfg2.ListEnvironments()
	if len(envs) == 0 {
		t.Fatal("no environments after migration")
	}
	refs := apicfg.SecretVariableRefs(&envs[0])
	if len(refs) == 0 {
		t.Fatal("secret var not converted to credential ref")
	}
	sec, err := creds.Resolve(context.Background(), refs[0].CredentialRef)
	if err != nil {
		t.Fatalf("resolve migrated secret failed: %v", err)
	}
	if len(sec) == 0 {
		t.Fatal("migrated secret empty")
	}
}
