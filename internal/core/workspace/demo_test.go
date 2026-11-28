package workspace

// G87 · 最小消费者往返演示（可复跑脚本 scripts/run-workspace-demo.ps1）。
//
// 三条路径：
//  1. 空工作区恢复：源 → 包 → 预检 → 应用 → 冷重开 → 补凭据提示；
//  2. 既有冲突：同 ID 不同内容 → skip/replace 语义；
//  3. 失败后恢复：注入故障 → RecoverPending → 完整旧配置 → 重试成功。
//
// 全程使用隔离工作区与占位秘密；输出经 t.Log 呈现。

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/core/assets"
	"opstool/internal/core/credentials"
	"opstool/internal/core/sshcfg"
)

// refListerAdapter 把真实 credentials.Store 适配为预检探针。
type refListerAdapter struct{ store *credentials.Store }

func (a refListerAdapter) ListRefs() []string {
	var out []string
	for _, e := range a.store.List() {
		out = append(out, string(e.Ref))
	}
	return out
}

func TestDemoWorkspaceRecoveryRoundTrip(t *testing.T) {
	source := sampleSource(t) // 中文/同名不同 ID/多环境同名变量/待迁移秘密
	pkgPath := filepath.Join(t.TempDir(), PackageFileName(time.Now()))

	// 源工作区 → 配置包。
	pkg, err := Snapshot(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := WritePackage(pkg, pkgPath); err != nil {
		t.Fatal(err)
	}
	t.Logf("[1] 配置包生成: %s（待补 %d 项）", filepath.Base(pkgPath), len(pkg.Manifest.Pending))

	// ---- 路径 1：空工作区 ----
	empty := t.TempDir()
	loaded, err := LoadPackage(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(loaded, empty, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("[2] 预检（空工作区）: 新增 %d、需补凭据 %d、需重信任 %d",
		countAction(plan, "add"), len(plan.NeedsCredential), len(plan.NeedsTrust))
	if _, err := Apply(loaded, plan, empty, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	// 冷重开（真实入口）+ 补凭据。
	a, s := openTargetStores(t, empty)
	if len(a.List()) != 2 || len(s.ListEnvironments()) != 2 {
		t.Fatalf("冷重开状态不符: %d/%d", len(a.List()), len(s.ListEnvironments()))
	}
	creds, err := credentials.Open(filepath.Join(empty, "credentials.json"), credentials.SystemProtector())
	if err != nil {
		t.Fatal(err)
	}
	plan2, err := BuildPlan(loaded, empty, refListerAdapter{creds}, mustTrustProbe(t, empty))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("[3] 冷重开后补凭据提示: 需补 %d 项、需重信任 %d 主机（走现有凭据/信任流程）",
		len(plan2.NeedsCredential), len(plan2.NeedsTrust))
	// 用户补齐一条凭据后，需补清单收敛。
	if err := creds.Put("cred://prod/dba", credentials.KindPassword, map[string]string{"password": "test-placeholder-pw"}); err != nil {
		t.Fatal(err)
	}
	plan3, err := BuildPlan(loaded, empty, refListerAdapter{creds}, mustTrustProbe(t, empty))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan3.NeedsCredential) != len(plan2.NeedsCredential)-1 {
		t.Fatalf("补凭据后清单应收敛: %d -> %d", len(plan2.NeedsCredential), len(plan3.NeedsCredential))
	}

	// ---- 路径 2：既有冲突（skip 保留本地；replace 覆盖）----
	existing := t.TempDir()
	a2, _ := openTargetStores(t, existing)
	if err := a2.Save(recordFromEntry(pkg.Assets[0], "本地改动版")); err != nil {
		t.Fatal(err)
	}
	planExisting, err := BuildPlan(loaded, existing, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if countAction(planExisting, "conflict") != 1 {
		t.Fatalf("应识别同 ID 冲突: %+v", planExisting.Items)
	}
	if _, err := Apply(loaded, planExisting, existing, ApplyOptions{Rule: ConflictSkip}); err != nil {
		t.Fatal(err)
	}
	rec, _ := a2.Get(pkg.Assets[0].ID)
	if rec.Name != "本地改动版" {
		t.Fatalf("skip 应保留本地版本: %+v", rec)
	}
	planExisting2, err := BuildPlan(loaded, existing, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(loaded, planExisting2, existing, ApplyOptions{Rule: ConflictReplace}); err != nil {
		t.Fatal(err)
	}
	a3, _ := openTargetStores(t, existing)
	if rec3, _ := a3.Get(pkg.Assets[0].ID); rec3.Name != pkg.Assets[0].Name {
		t.Fatalf("replace 应覆盖为包内内容: %+v", rec3)
	}
	t.Logf("[4] 既有冲突路径: skip 保留本地、replace 覆盖为包内容（均验证）")

	// ---- 路径 3：失败后恢复 ----
	recovery := t.TempDir()
	planR, err := BuildPlan(loaded, recovery, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Apply(loaded, planR, recovery, ApplyOptions{FaultInject: func(stage ApplyStage) error {
		if stage == StageRenamed {
			return fmt.Errorf("注入：替换后中止")
		}
		return nil
	}})
	if err == nil {
		t.Fatal("注入应中止")
	}
	recReport, err := RecoverPending(recovery)
	if err != nil {
		t.Fatal(err)
	}
	// Apply 在替换后注入失败时已内联回滚；RecoverPending 幂等确认无残留。
	t.Logf("[5] 恢复动作: 内联回滚完成，RecoverPending 残留=%v（文件 %d）",
		recReport.HadPendingImport, len(recReport.Files))
	a4, _ := openTargetStores(t, recovery)
	if len(a4.List()) != 0 {
		t.Fatalf("恢复后应为完整旧配置（空）: %d", len(a4.List()))
	}
	planR2, err := BuildPlan(loaded, recovery, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(loaded, planR2, recovery, ApplyOptions{}); err != nil {
		t.Fatalf("恢复后重试应成功: %v", err)
	}
	a5, _ := openTargetStores(t, recovery)
	if len(a5.List()) != 2 {
		t.Fatalf("重试后应完整导入: %d", len(a5.List()))
	}
	t.Logf("[6] 失败恢复路径: 回滚 → 完整旧配置 → 重试成功（完整新配置）")
}

// recordFromEntry 把包内资产条目转成存储记录（demo 用）。
func recordFromEntry(e AssetEntry, name string) assets.Record {
	return assets.Record{
		ID: e.ID, Name: name, Environment: e.Environment, Driver: e.Driver,
		Host: e.Host, Port: e.Port, Database: e.Database, TLSMode: e.TLSMode,
		CredentialRef: e.CredentialRef, ReadOnly: e.ReadOnly,
	}
}

func mustTrustProbe(t *testing.T, dir string) TrustProbe {
	t.Helper()
	store, err := sshcfg.Open(filepath.Join(dir, TrustFile))
	if err != nil {
		t.Fatal(err)
	}
	return StoreTrustProbe(store)
}

func countAction(plan *Plan, action string) int {
	n := 0
	for _, item := range plan.Items {
		if item.Action == action {
			n++
		}
	}
	return n
}
