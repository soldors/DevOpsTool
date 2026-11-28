package apicfg

// G86 · 旧版受保护变量迁移：故障注入、冲突策略与真实子进程中断恢复。
//
// 契约核对：凭据逐条完整写入并确认可用后，才提交配置引用并移除旧明文；
// 任一凭据失败 → 配置文件保持原样（可恢复、可重试）；配置提交失败 →
// 同上；凭据冲突按策略拒绝或经确认覆盖；重试幂等。

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

// migrateFixture 组装 v1 配置（3 条明文秘密）+ 真实凭据存储。
func migrateFixture(t *testing.T, dir string) (*Store, *credentials.Store) {
	t.Helper()
	env := map[string]any{
		"id": "env-mig", "name": "迁移环境",
		"variables": []map[string]any{
			{"key": "tok1", "secret": true, "value": "test-secret-value-1"},
			{"key": "tok2", "secret": true, "value": "test-secret-value-2"},
			{"key": "tok3", "secret": true, "value": "test-secret-value-3"},
		},
	}
	if err := writeTestJSON(filepath.Join(dir, "api.json"), map[string]any{
		"version": 1, "environments": []any{env},
	}); err != nil {
		t.Fatal(err)
	}
	creds, err := credentials.Open(filepath.Join(dir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	store, err := Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	return store, creds
}

func writeTestJSON(path string, v any) error {
	data, err := jsonMarshalIndentTest(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func jsonMarshalIndentTest(v any) ([]byte, error) {
	return json.MarshalIndent(v, "", "  ")
}

func countTempResidue(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".apicfg-") || strings.HasPrefix(e.Name(), ".cred") {
			n++
		}
	}
	return n
}

func putAll(t *testing.T, creds *credentials.Store) func(ref core.CredentialRef, key, value string) error {
	t.Helper()
	return func(ref core.CredentialRef, key, value string) error {
		return creds.Put(ref, credentials.KindAPIKey, map[string]string{"apiKey": value})
	}
}

func TestMigrateLegacyFaultAtNthCredential(t *testing.T) {
	dir := t.TempDir()
	store, creds := migrateFixture(t, dir)
	calls := 0
	failAt := 2
	n, err := store.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		calls++
		if calls == failAt {
			return fmt.Errorf("注入第 %d 条失败", failAt)
		}
		return putAll(t, creds)(ref, key, value)
	})
	if err == nil || !strings.Contains(err.Error(), "可重试") {
		t.Fatalf("第 2 条失败应可重试: %v", err)
	}
	if n != 0 {
		t.Fatalf("失败时迁移数应为 0: %d", n)
	}
	// 配置文件保持原样：明文仍在（可恢复）。
	raw, _ := os.ReadFile(filepath.Join(dir, "api.json"))
	if !strings.Contains(string(raw), "test-secret-value-1") {
		t.Fatal("配置提交前明文必须保留（可恢复）")
	}
	// 第 1 条凭据已写入（幂等重试覆盖同一引用）。
	if _, err := creds.Resolve(t.Context(), "apivar:env-mig:tok1"); err != nil {
		t.Fatalf("第 1 条凭据应已写入: %v", err)
	}
	// 清除注入后重试 → 全部迁移，明文移除。
	n, err = store.MigrateLegacySecrets(putAll(t, creds))
	if err != nil || n != 3 {
		t.Fatalf("重试应迁移 3 条: %d %v", n, err)
	}
	raw2, _ := os.ReadFile(filepath.Join(dir, "api.json"))
	if strings.Contains(string(raw2), "test-secret-value") {
		t.Fatal("迁移成功后明文应移除")
	}
	reopened, err := Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if pending := reopened.PendingLegacySecrets(); len(pending) != 0 {
		t.Fatalf("冷重启后不应有待迁移: %d", len(pending))
	}
	env, _ := reopened.GetEnvironment("env-mig")
	for _, v := range env.Variables {
		if v.CredentialRef == "" {
			t.Fatalf("迁移后应携带凭据引用: %+v", v)
		}
	}
	if residue := countTempResidue(t, dir); residue != 0 {
		t.Fatalf("临时文件残留 %d", residue)
	}
	// 幂等：再次迁移返回 0。
	n, err = reopened.MigrateLegacySecrets(putAll(t, creds))
	if err != nil || n != 0 {
		t.Fatalf("再次迁移应为 0: %d %v", n, err)
	}
}

func TestMigrateLegacyConfigCommitFailure(t *testing.T) {
	dir := t.TempDir()
	store, creds := migrateFixture(t, dir)
	store.SetReplaceFileForTest(func(from, to string) error {
		return fmt.Errorf("注入配置替换失败")
	})
	n, err := store.MigrateLegacySecrets(putAll(t, creds))
	if err == nil {
		t.Fatal("配置提交失败应报错")
	}
	_ = n
	// 凭据已全部写入；配置文件原样（明文保留）。
	raw, _ := os.ReadFile(filepath.Join(dir, "api.json"))
	if !strings.Contains(string(raw), "test-secret-value-3") {
		t.Fatal("配置提交失败后明文必须保留")
	}
	store.SetReplaceFileForTest(nil)
	n, err = store.MigrateLegacySecrets(putAll(t, creds))
	if err != nil || n != 3 {
		t.Fatalf("恢复后重试应成功: %d %v", n, err)
	}
	if residue := countTempResidue(t, dir); residue != 0 {
		t.Fatalf("临时文件残留 %d", residue)
	}
}

func TestMigrateLegacyConflictPolicies(t *testing.T) {
	dir := t.TempDir()
	store, creds := migrateFixture(t, dir)
	// 预置同引用凭据（已有不同内容）。
	conflictRef := core.CredentialRef("apivar:env-mig:tok1")
	if err := creds.Put(conflictRef, credentials.KindAPIKey, map[string]string{"apiKey": "existing-different-value"}); err != nil {
		t.Fatal(err)
	}
	probe := func(ref core.CredentialRef) (bool, error) {
		for _, e := range creds.List() {
			if e.Ref == ref {
				return true, nil
			}
		}
		return false, nil
	}
	// 拒绝策略：迁移取消，文件零改动。
	n, err := store.MigrateLegacySecretsChecked(putAll(t, creds), probe, ConflictReject)
	if err == nil || !core.IsKind(err, core.ErrState) || !strings.Contains(err.Error(), "apivar:env-mig:tok1") {
		t.Fatalf("拒绝策略应列出冲突引用: %v", err)
	}
	if n != 0 {
		t.Fatal("拒绝策略不应迁移")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "api.json"))
	if !strings.Contains(string(raw), "test-secret-value-1") {
		t.Fatal("拒绝策略下明文应保留")
	}
	if resolved, err := creds.Resolve(t.Context(), conflictRef); err != nil || resolved["apiKey"] != "existing-different-value" {
		t.Fatalf("既有凭据内容不应被改动: %v %v", resolved, err)
	}
	// 经确认覆盖：迁移完成。
	n, err = store.MigrateLegacySecretsChecked(putAll(t, creds), probe, ConflictOverwrite)
	if err != nil || n != 3 {
		t.Fatalf("覆盖策略应迁移: %d %v", n, err)
	}
}

// ---- 真实子进程中断场景 ----

// TestMigrateInterruptionHelper 是子进程入口（由父测试以自身二进制重新执行）。
func TestMigrateInterruptionHelper(t *testing.T) {
	dir := os.Getenv("OPSTOOL_MIGRATE_HELPER_DIR")
	if dir == "" {
		t.Skip("helper 模式：未设置 OPSTOOL_MIGRATE_HELPER_DIR")
	}
	exitAfter := os.Getenv("OPSTOOL_MIGRATE_EXIT_AFTER") // "2" = 第 2 条凭据后中断；"commit" = 提交后中断
	creds, err := credentials.Open(filepath.Join(dir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		fmt.Fprintln(os.Stderr, "helper open credentials:", err)
		os.Exit(3)
	}
	store, err := Open(filepath.Join(dir, "api.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "helper open api:", err)
		os.Exit(3)
	}
	count := 0
	_, migrateErr := store.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		count++
		if err := creds.Put(ref, credentials.KindAPIKey, map[string]string{"apiKey": value}); err != nil {
			return err
		}
		if exitAfter == fmt.Sprint(count) {
			// 模拟进程在配置提交前被杀死：凭据已写，明文未移除。
			os.Exit(70)
		}
		return nil
	})
	if migrateErr != nil {
		fmt.Fprintln(os.Stderr, "helper migrate:", migrateErr)
		os.Exit(4)
	}
	if exitAfter == "commit" {
		os.Exit(70) // 提交完成后中断
	}
	os.Exit(0)
}

func runMigrateHelper(t *testing.T, dir, exitAfter string) *exec.ExitError {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run", "^TestMigrateInterruptionHelper$", "-test.v")
	cmd.Env = append(os.Environ(),
		"OPSTOOL_MIGRATE_HELPER_DIR="+dir,
		"OPSTOOL_MIGRATE_EXIT_AFTER="+exitAfter,
	)
	err = cmd.Run()
	var exitErr *exec.ExitError
	if !errorsAsExit(err, &exitErr) {
		t.Fatalf("helper 异常退出: %v", err)
	}
	return exitErr
}

func errorsAsExit(err error, target **exec.ExitError) bool {
	if e, ok := err.(*exec.ExitError); ok {
		*target = e
		return true
	}
	return false
}

func TestMigrateSubprocessInterruptionBeforeCommit(t *testing.T) {
	dir := t.TempDir()
	migrateFixture(t, dir)
	// 子进程在第 2 条凭据写完后被中断（配置提交前）。
	exitErr := runMigrateHelper(t, dir, "2")
	if exitErr == nil || exitErr.ExitCode() != 70 {
		t.Fatalf("helper 应以 70 退出: %v", exitErr)
	}
	// 冷重启：重新打开真实凭据存储（子进程写入的内容经文件落盘）。
	creds, err := credentials.Open(filepath.Join(dir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	// 冷重启核对 1：配置文件仍是 v1、明文保留（可恢复）。
	raw, _ := os.ReadFile(filepath.Join(dir, "api.json"))
	if !strings.Contains(string(raw), `"version": 1`) {
		t.Fatal("中断后配置应保持 v1")
	}
	if !strings.Contains(string(raw), "test-secret-value-1") {
		t.Fatal("中断后明文应保留")
	}
	reopened, err := Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if pending := reopened.PendingLegacySecrets(); len(pending) != 3 {
		t.Fatalf("中断后应有 3 条待迁移: %d", len(pending))
	}
	// 冷重启核对 2：已写入的凭据引用可解析（同用户 DPAPI）。
	for _, ref := range []string{"apivar:env-mig:tok1", "apivar:env-mig:tok2"} {
		if _, err := creds.Resolve(t.Context(), core.CredentialRef(ref)); err != nil {
			t.Fatalf("中断前写入的凭据应可解析 %s: %v", ref, err)
		}
	}
	// 父进程完成迁移：幂等覆盖前两条 + 写入第三条，提交配置。
	n, err := reopened.MigrateLegacySecrets(putAll(t, creds))
	if err != nil || n != 3 {
		t.Fatalf("重试应完成迁移: %d %v", n, err)
	}
	final, err := Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if pending := final.PendingLegacySecrets(); len(pending) != 0 {
		t.Fatalf("完成后不应有待迁移: %d", len(pending))
	}
	raw2, _ := os.ReadFile(filepath.Join(dir, "api.json"))
	if strings.Contains(string(raw2), "test-secret-value") {
		t.Fatal("完成后明文应移除")
	}
	if residue := countTempResidue(t, dir); residue != 0 {
		t.Fatalf("临时文件残留 %d", residue)
	}
}

func TestMigrateSubprocessInterruptionAfterCommit(t *testing.T) {
	dir := t.TempDir()
	_, creds := migrateFixture(t, dir)
	// 子进程在迁移完全提交后被中断。
	exitErr := runMigrateHelper(t, dir, "commit")
	if exitErr == nil || exitErr.ExitCode() != 70 {
		t.Fatalf("helper 应以 70 退出: %v", exitErr)
	}
	creds, err := credentials.Open(filepath.Join(dir, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	// 冷重启：迁移已完成 —— 不再有待迁移，明文已移除，引用就位。
	reopened, err := Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if pending := reopened.PendingLegacySecrets(); len(pending) != 0 {
		t.Fatalf("提交后中断不应有待迁移: %d", len(pending))
	}
	env, _ := reopened.GetEnvironment("env-mig")
	for _, v := range env.Variables {
		if v.CredentialRef == "" || v.Value != "" {
			t.Fatalf("引用就位且无明文: %+v", v)
		}
	}
	for _, ref := range []string{"apivar:env-mig:tok1", "apivar:env-mig:tok2", "apivar:env-mig:tok3"} {
		if _, err := creds.Resolve(t.Context(), core.CredentialRef(ref)); err != nil {
			t.Fatalf("子进程写入的凭据应可解析 %s: %v", ref, err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "api.json"))
	if strings.Contains(string(raw), "test-secret-value") {
		t.Fatal("提交后明文应移除")
	}
	// 再次迁移：幂等 0。
	n, err := reopened.MigrateLegacySecrets(putAll(t, creds))
	if err != nil || n != 0 {
		t.Fatalf("重复迁移应为 0: %d %v", n, err)
	}
}
