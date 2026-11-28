package workspace

// G84 · 配置快照的夹具验证：白名单与占位、清单摘要、预检拒绝、
// 中文/同名不同 ID/多环境同名变量、被排除字段落盘检查。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
)

// writeSourceFiles 组装一个源工作区夹具（assets/api/ssh_trust 三个文件）。
func writeSourceFiles(t *testing.T, dir string, assetsEnv any, apiEnv any, trustRecords []sshTrustRecord) {
	t.Helper()
	if assetsEnv != nil {
		if err := writeJSON(filepath.Join(dir, AssetsFile), assetsEnv); err != nil {
			t.Fatal(err)
		}
	}
	if apiEnv != nil {
		if err := writeJSON(filepath.Join(dir, APIFile), apiEnv); err != nil {
			t.Fatal(err)
		}
	}
	if trustRecords != nil {
		if err := writeJSON(filepath.Join(dir, TrustFile), map[string]any{
			"version": 1, "records": trustRecords,
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

type sshTrustRecord struct {
	Host        string    `json:"host"`
	Algorithm   string    `json:"algorithm"`
	Fingerprint string    `json:"fingerprint"`
	AddedAt     time.Time `json:"addedAt"`
}

func sampleSource(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	assetsEnv := map[string]any{
		"version": 1,
		"assets": []map[string]any{
			{
				"id": "asset-a1b2c3d4e5f6a7b8c9d0e1f2", "name": "中文生产库",
				"environment": "production", "driver": "postgres",
				"host": "db.prod.example", "port": 5432, "database": "orders",
				"tlsMode": "verify-full", "credentialRef": "cred://prod/dba",
				"readOnly": true,
				"createdAt": time.Now().Add(-time.Hour).UTC(), "updatedAt": time.Now().UTC(),
			},
			{
				// 同名不同 ID（大小写不同）。
				"id": "asset-b2c3d4e5f6a7b8c9d0e1f2a3", "name": "中文生产库",
				"environment": "testing", "driver": "postgres",
				"host": "db.test.example", "port": 5432, "database": "orders",
				"credentialRef": "cred://test/qa",
				"createdAt":     time.Now().UTC(), "updatedAt": time.Now().UTC(),
			},
		},
	}
	apiEnv := map[string]any{
		"version": 2,
		"collections": []map[string]any{
			{"id": "coll-c1", "name": "订单集合", "createdAt": time.Now().UTC(), "updatedAt": time.Now().UTC()},
		},
		"environments": []map[string]any{
			{
				"id": "env-prod", "name": "生产",
				"variables": []map[string]any{
					{"key": "base", "value": "https://api.prod.example"},
					{"key": "token", "secret": true, "credentialRef": "apivar:env-prod:token"},
				},
				"createdAt": time.Now().UTC(), "updatedAt": time.Now().UTC(),
			},
			{
				// 多环境同名变量（base 在两个环境都存在，值不同）。
				"id": "env-test", "name": "测试",
				"variables": []map[string]any{
					{"key": "base", "value": "https://api.test.example"},
					{"key": "token", "secret": true, "credentialRef": "apivar:env-test:token"},
				},
				"createdAt": time.Now().UTC(), "updatedAt": time.Now().UTC(),
			},
		},
		"requests": []map[string]any{
			{
				"id": "reqcfg-r1", "collectionId": "coll-c1", "name": "查询订单",
				"method": "GET",
				"url":    "{{base}}/v1/orders?token={{token}}&sig=literal-secret",
				"headers": []map[string]any{
					{"key": "Authorization", "value": "Bearer sk-live-value", "secret": true},
					{"key": "X-Trace", "value": "trace-plain-value"},
				},
				"body":       `{"q":"free-text"}`,
				"timeoutSec": 45,
				"authStyle":  "bearer", "credentialRef": "cred://api/token",
				"createdAt": time.Now().UTC(), "updatedAt": time.Now().UTC(),
			},
		},
	}
	writeSourceFiles(t, dir, assetsEnv, apiEnv, []sshTrustRecord{
		{Host: "ssh.example:22", Algorithm: "ssh-ed25519", Fingerprint: "SHA256:fingerprint-not-migratable", AddedAt: time.Now().UTC()},
	})
	return dir
}

func TestSnapshotWhitelistAndRedaction(t *testing.T) {
	dir := sampleSource(t)
	pkg, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Version != PackageVersion || pkg.Manifest.Format != PackageFormat {
		t.Fatalf("包版本/格式不符: %+v", pkg.Manifest)
	}
	// 白名单：资产两条（同名不同 ID 都保留）。
	if len(pkg.Assets) != 2 {
		t.Fatalf("资产数 %d ≠ 2", len(pkg.Assets))
	}
	if pkg.Assets[0].Name != "中文生产库" || pkg.Assets[1].Environment != core.EnvTesting {
		t.Fatalf("资产字段不符: %+v", pkg.Assets)
	}
	if pkg.Assets[0].CredentialRef != "cred://prod/dba" {
		t.Fatal("待补凭据引用必须保留")
	}
	// 请求：URL 查询串省略、认证信息规则、头值与正文占位。
	r := pkg.Requests[0]
	if r.URL != "{{base}}/v1/orders" {
		t.Fatalf("URL 查询串未省略: %q", r.URL)
	}
	if r.Body != "" {
		t.Fatalf("正文未占位: %q", r.Body)
	}
	for _, h := range r.Headers {
		if h.Value != "" {
			t.Fatalf("头值未占位: %+v", h)
		}
	}
	if r.CredentialRef != "cred://api/token" || r.AuthStyle != "bearer" {
		t.Fatalf("请求凭据引用/风格未保留: %+v", r)
	}
	// 环境变量：明文值占位，受保护变量引用保留；多环境同名变量独立保留。
	if len(pkg.Environments) != 2 {
		t.Fatalf("环境数 %d ≠ 2", len(pkg.Environments))
	}
	for _, env := range pkg.Environments {
		for _, v := range env.Variables {
			if v.Value != "" {
				t.Fatalf("变量值未占位: %+v", v)
			}
			if v.Key == "token" && v.CredentialRef == "" {
				t.Fatalf("受保护变量引用丢失: %+v", v)
			}
		}
	}
	// 主机信任：只有主机名，无指纹。
	if len(pkg.PendingTrustHosts) != 1 || pkg.PendingTrustHosts[0] != "ssh.example:22" {
		t.Fatalf("待重信任主机不符: %v", pkg.PendingTrustHosts)
	}
	// 待补清单覆盖各类型。
	kinds := map[string]bool{}
	for _, p := range pkg.Manifest.Pending {
		kinds[p.Kind] = true
	}
	for _, want := range []string{"asset-credential", "request-credential", "env-var-value", "env-var-credential", "url-query", "header-value", "request-body", "ssh-host-trust"} {
		if !kinds[want] {
			t.Fatalf("待补清单缺少 %s", want)
		}
	}
	// 完整性摘要：包摘要与节摘要可复算。
	if pkg.Manifest.PackageDigest == "" || pkg.Manifest.PackageDigest != PackageDigest(pkg) {
		t.Fatal("包摘要不符")
	}
	for name, want := range SectionDigests(pkg) {
		if pkg.Manifest.Digests[name] != want {
			t.Fatalf("节 %s 摘要不符", name)
		}
	}
}

func TestSnapshotExcludedFieldsNeverOnDisk(t *testing.T) {
	dir := sampleSource(t)
	pkg, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), PackageFileName(time.Now()))
	if err := WritePackage(pkg, dest); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	// 被排除的秘密值不得落盘（源夹具中的自由文本秘密与指纹）。
	for _, secret := range []string{
		"sk-live-value", "trace-plain-value", "literal-secret",
		"fingerprint-not-migratable", "SHA256:fingerprint",
		"https://api.prod.example", "https://api.test.example",
	} {
		if strings.Contains(text, secret) {
			t.Fatalf("配置包泄漏 %q", secret)
		}
	}
	if !strings.Contains(text, "中文生产库") {
		t.Fatal("白名单字段（中文名）应保留")
	}
	// 落盘文件可回读且摘要一致。
	loaded, err := LoadPackage(dest)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Manifest.PackageDigest != pkg.Manifest.PackageDigest {
		t.Fatal("回读摘要与生成摘要不一致")
	}
}

func TestLoadPackageRejects(t *testing.T) {
	dir := sampleSource(t)
	pkg, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()

	mustWrite := func(name string, v any) string {
		t.Helper()
		p := filepath.Join(tmp, name)
		if err := writeJSON(p, v); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 未受支持的包版本。
	future := *pkg
	future.Version = PackageVersion + 1
	if _, err := LoadPackage(mustWrite("future"+packageExt, future)); err == nil {
		t.Fatal("未来版本应拒绝")
	}
	// 完整性破坏：篡改节内容。
	tampered := *pkg
	tampered.Requests[0].Name = "篡改后的请求"
	if _, err := LoadPackage(mustWrite("tampered"+packageExt, tampered)); err == nil {
		t.Fatal("篡改内容应被摘要校验拒绝")
	}
	// 重复条目。
	dup := *pkg
	dup.Collections = append(dup.Collections, dup.Collections[0])
	if _, err := LoadPackage(mustWrite("dup"+packageExt, dup)); err == nil {
		t.Fatal("重复条目应拒绝")
	}
	// 异常路径形态的 ID。
	bad := *pkg
	bad.Collections[0].ID = `..\evil`
	if _, err := LoadPackage(mustWrite("badid"+packageExt, bad)); err == nil {
		t.Fatal("异常 ID 应拒绝")
	}
	// 目录而非文件。
	if _, err := LoadPackage(tmp); err == nil {
		t.Fatal("目录应拒绝")
	}
}

func TestSnapshotRejectsCorruptAndDuplicateSources(t *testing.T) {
	t.Run("资产文件损坏", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, AssetsFile), []byte("{corrupted"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Snapshot(dir); err == nil {
			t.Fatal("损坏源文件应拒绝")
		}
	})
	t.Run("资产重复条目", func(t *testing.T) {
		dir := t.TempDir()
		rec := map[string]any{"id": "asset-dup1", "name": "重复", "environment": "testing", "driver": "postgres", "host": "h", "port": 5432, "credentialRef": "cred://x"}
		if err := writeJSON(filepath.Join(dir, AssetsFile), map[string]any{
			"version": 1, "assets": []any{rec, rec},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := Snapshot(dir); err == nil || !strings.Contains(err.Error(), "重复") {
			t.Fatalf("重复资产条目应拒绝: %v", err)
		}
	})
	t.Run("API 配置未来版本", func(t *testing.T) {
		dir := t.TempDir()
		if err := writeJSON(filepath.Join(dir, APIFile), map[string]any{"version": 99}); err != nil {
			t.Fatal(err)
		}
		if _, err := Snapshot(dir); err == nil {
			t.Fatal("未来版本应拒绝")
		}
	})
	t.Run("信任文件损坏", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, TrustFile), []byte("not-json"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Snapshot(dir); err == nil {
			t.Fatal("损坏信任文件应拒绝")
		}
	})
}

func TestSnapshotEmptyWorkspace(t *testing.T) {
	dir := t.TempDir() // 空工作区：全部空节
	pkg, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Assets)+len(pkg.Collections)+len(pkg.Environments)+len(pkg.Requests) != 0 {
		t.Fatal("空工作区应为空包")
	}
	if pkg.Manifest.PackageDigest == "" {
		t.Fatal("空包仍应有摘要")
	}
}

// 与真实存储模型互操作的编译期一致性检查（字段名漂移会被 json 键捕获）。
func TestSourceModelsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := assets.Open(filepath.Join(dir, AssetsFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{
		Name: "夹具资产", Environment: core.EnvTesting, Driver: core.DriverPostgres,
		Host: "h.example", Port: 5432, Database: "db", CredentialRef: "cred://x",
	}); err != nil {
		t.Fatal(err)
	}
	api, err := apicfg.Open(filepath.Join(dir, APIFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := api.SaveCollection(apicfg.Collection{Name: "夹具集合"}); err != nil {
		t.Fatal(err)
	}
	pkg, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Assets) != 1 || len(pkg.Collections) != 1 {
		t.Fatalf("经真实存储写入的快照不符: %+v", pkg.Manifest.Counts)
	}
}
