package workspace

// G85 · 预检/应用/恢复的往返验证：空工作区恢复、既有工作区安全导入、
// 冲突规则、重导入不堆积、计划绑定复核、单写者锁、故障注入与冷恢复。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
)

type stubRefLister struct{ refs []string }

func (s stubRefLister) ListRefs() []string { return s.refs }

type stubTrust struct{ hosts []string }

func (s stubTrust) Trusted(hostPort string) bool {
	for _, h := range s.hosts {
		if h == hostPort {
			return true
		}
	}
	return false
}

// makePackage 从源夹具生成并落盘配置包，返回加载后的包。
func makePackage(t *testing.T) (*Package, string) {
	t.Helper()
	dir := sampleSource(t)
	pkg, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), PackageFileName(pkg.Manifest.GeneratedAt))
	if err := WritePackage(pkg, dest); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPackage(dest)
	if err != nil {
		t.Fatal(err)
	}
	return loaded, dest
}

func openTargetStores(t *testing.T, dir string) (*assets.Store, *apicfg.Store) {
	t.Helper()
	a, err := assets.Open(filepath.Join(dir, AssetsFile))
	if err != nil {
		t.Fatal(err)
	}
	s, err := apicfg.Open(filepath.Join(dir, APIFile))
	if err != nil {
		t.Fatal(err)
	}
	return a, s
}

func TestApplyToEmptyWorkspaceAndColdReopen(t *testing.T) {
	pkg, _ := makePackage(t)
	target := t.TempDir()

	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.EmptyTarget {
		t.Fatal("空目标应识别为空工作区")
	}
	if len(plan.NeedsCredential) == 0 || len(plan.NeedsTrust) == 0 {
		t.Fatalf("空目标应列出全部需补凭据与需重信任主机: %+v", plan)
	}
	adds := 0
	for _, item := range plan.Items {
		if item.Action == "add" {
			adds++
		}
	}
	if adds != len(plan.Items) {
		t.Fatal("空目标全部条目应为新增")
	}

	report, err := Apply(pkg, plan, target, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Added != len(plan.Items) {
		t.Fatalf("应用计数不符: %+v", report)
	}

	// 冷重开：经现有 assets/apicfg 入口核对记录与关联。
	a, s := openTargetStores(t, target)
	if len(a.List()) != 2 {
		t.Fatalf("资产数 %d ≠ 2", len(a.List()))
	}
	rec, ok := a.Get(core.AssetID("asset-a1b2c3d4e5f6a7b8c9d0e1f2"))
	if !ok || rec.Name != "中文生产库" || rec.CredentialRef != "cred://prod/dba" || !rec.ReadOnly {
		t.Fatalf("资产记录不符: %+v", rec)
	}
	if _, ok := a.Get(core.AssetID("asset-b2c3d4e5f6a7b8c9d0e1f2a3")); !ok {
		t.Fatal("同名不同 ID 的第二条资产应保留")
	}
	if len(s.ListCollections()) != 1 || s.ListCollections()[0].Name != "订单集合" {
		t.Fatalf("集合不符: %+v", s.ListCollections())
	}
	if len(s.ListEnvironments()) != 2 {
		t.Fatalf("环境数 %d ≠ 2", len(s.ListEnvironments()))
	}
	// 明文变量待补、受保护变量引用保留。
	env, _ := s.GetEnvironment("env-prod")
	var base, token *apicfg.Variable
	for i := range env.Variables {
		switch env.Variables[i].Key {
		case "base":
			base = &env.Variables[i]
		case "token":
			token = &env.Variables[i]
		}
	}
	if base == nil || base.Value != "" || !base.PendingValue {
		t.Fatalf("明文变量应为待补: %+v", base)
	}
	if token == nil || token.CredentialRef != "apivar:env-prod:token" {
		t.Fatalf("受保护变量引用不符: %+v", token)
	}
	// 请求 → 集合关联。
	reqs := s.ListRequests("coll-c1")
	if len(reqs) != 1 || reqs[0].Name != "查询订单" || reqs[0].URL != "{{base}}/v1/orders" {
		t.Fatalf("请求关联不符: %+v", reqs)
	}
	// 无日志/锁残留。
	if _, err := os.Stat(filepath.Join(target, journalName)); !os.IsNotExist(err) {
		t.Fatal("导入日志应清理")
	}
	if _, err := os.Stat(filepath.Join(target, lockName)); !os.IsNotExist(err) {
		t.Fatal("单写者锁应清理")
	}
}

func TestApplyExistingWorkspacePreservesAndNoDuplication(t *testing.T) {
	pkg, _ := makePackage(t)
	target := t.TempDir()

	// 预置无关配置与一个同 ID 不同内容的资产。
	a, s := openTargetStores(t, target)
	if err := a.Save(assets.Record{
		Name: "无关资产", Environment: core.EnvDevelopment, Driver: core.DriverPostgres,
		Host: "other.example", Port: 5432, CredentialRef: "cred://other",
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.Save(assets.Record{
		ID:   core.AssetID("asset-a1b2c3d4e5f6a7b8c9d0e1f2"),
		Name: "本地改过的生产库", Environment: core.EnvProduction, Driver: core.DriverPostgres,
		Host: "db.changed.example", Port: 5432, CredentialRef: "cred://local",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCollection(apicfg.Collection{ID: "coll-local", Name: "本地集合"}); err != nil {
		t.Fatal(err)
	}

	plan, err := BuildPlan(pkg, target, stubRefLister{refs: []string{"cred://prod/dba", "cred://test/qa", "cred://api/token", "apivar:env-prod:token", "apivar:env-test:token"}}, stubTrust{hosts: []string{"ssh.example:22"}})
	if err != nil {
		t.Fatal(err)
	}
	var conflicts int
	for _, item := range plan.Items {
		if item.Action == "conflict" {
			conflicts++
		}
	}
	if conflicts != 1 {
		t.Fatalf("应恰一个同 ID 冲突（本地改过的资产）: %+v", plan.Items)
	}
	if len(plan.NeedsCredential) != 0 {
		t.Fatalf("凭据齐全时不应有需补: %v", plan.NeedsCredential)
	}
	if len(plan.NeedsTrust) != 0 {
		t.Fatalf("主机已信任时不应有需重信任: %v", plan.NeedsTrust)
	}

	// 默认规则（skip）：冲突跳过，无关配置保留，新增插入。
	report, err := Apply(pkg, plan, target, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Skipped != 1 {
		t.Fatalf("冲突应跳过: %+v", report)
	}
	a2, s2 := openTargetStores(t, target)
	if len(a2.List()) != 3 { // 无关 + 冲突保留本地 + 新增 1 条
		t.Fatalf("资产数 %d ≠ 3", len(a2.List()))
	}
	if rec, _ := a2.Get(core.AssetID("asset-a1b2c3d4e5f6a7b8c9d0e1f2")); rec.Host != "db.changed.example" {
		t.Fatalf("冲突跳过后本地资产应原样: %+v", rec)
	}
	if _, ok := s2.GetEnvironment("coll-local"); ok {
		t.Fatal("集合不应出现在环境中")
	}
	if _, ok := s2.GetRequest("reqcfg-r1"); !ok {
		t.Fatal("新增请求应存在")
	}

	// 重复导入同一包（skip 规则）：无新增堆积；冲突项按 skip 语义继续
	// 保留本地版本（不收敛为 identical，属预期）。
	plan2, err := BuildPlan(pkg, target, stubRefLister{refs: []string{"cred://prod/dba", "cred://test/qa", "cred://api/token", "apivar:env-prod:token", "apivar:env-test:token"}}, stubTrust{hosts: []string{"ssh.example:22"}})
	if err != nil {
		t.Fatal(err)
	}
	identical := 0
	for _, item := range plan2.Items {
		if item.Action == "identical" {
			identical++
		}
	}
	if identical != len(plan2.Items)-1 || identical == 0 {
		t.Fatalf("重复导入应仅剩同 ID 冲突一项: %+v", plan2.Items)
	}
	report2, err := Apply(pkg, plan2, target, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report2.Added != 0 || report2.Skipped != 1 || report2.Identical != identical {
		t.Fatalf("重复导入不应堆积: %+v", report2)
	}
	a3, s3 := openTargetStores(t, target)
	if len(a3.List()) != 3 || len(s3.ListCollections()) != 2 || len(s3.ListEnvironments()) != 2 {
		t.Fatalf("重复导入后数量不变: %d/%d/%d", len(a3.List()), len(s3.ListCollections()), len(s3.ListEnvironments()))
	}
}

func TestApplyConflictReplaceAndKeepCopy(t *testing.T) {
	pkg, _ := makePackage(t)
	target := t.TempDir()
	a, _ := openTargetStores(t, target)
	if err := a.Save(assets.Record{
		ID:   core.AssetID("asset-a1b2c3d4e5f6a7b8c9d0e1f2"),
		Name: "本地版本", Environment: core.EnvProduction, Driver: core.DriverPostgres,
		Host: "db.changed.example", Port: 5432, CredentialRef: "cred://local",
	}); err != nil {
		t.Fatal(err)
	}

	// replace：包内内容替换目标条目。
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(pkg, plan, target, ApplyOptions{Rule: ConflictReplace}); err != nil {
		t.Fatal(err)
	}
	a2, _ := openTargetStores(t, target)
	if rec, _ := a2.Get(core.AssetID("asset-a1b2c3d4e5f6a7b8c9d0e1f2")); rec.Host != "db.prod.example" {
		t.Fatalf("replace 应替换为包内内容: %+v", rec)
	}

	// keep-copy：目标保留，包内条目以新 ID 作为副本导入。
	a3, _ := openTargetStores(t, target)
	_ = a3
	if err := os.WriteFile(filepath.Join(target, AssetsFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(target, AssetsFile))
	// 重新构造本地版本（与包内容不同）。
	a4, _ := openTargetStores(t, target)
	if err := a4.Save(assets.Record{
		ID:   core.AssetID("asset-a1b2c3d4e5f6a7b8c9d0e1f2"),
		Name: "中文生产库", Environment: core.EnvProduction, Driver: core.DriverMSSQL,
		Host: "db.local.example", Port: 1433, CredentialRef: "cred://local",
	}); err != nil {
		t.Fatal(err)
	}
	plan2, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	report, err := Apply(pkg, plan2, target, ApplyOptions{Rule: ConflictKeepCopy})
	if err != nil {
		t.Fatal(err)
	}
	// 两项冲突：同 ID 内容不同 + 包内第二条资产与本地同名（ID 不同）。
	if report.Copied != 2 || len(report.Remapped) != 2 {
		t.Fatalf("keep-copy 应产生两个副本: %+v", report)
	}
	a5, _ := openTargetStores(t, target)
	if rec, _ := a5.Get(core.AssetID("asset-a1b2c3d4e5f6a7b8c9d0e1f2")); rec.Host != "db.local.example" {
		t.Fatal("keep-copy 后目标条目应保留")
	}
	newID, remapped := report.Remapped["asset-a1b2c3d4e5f6a7b8c9d0e1f2"]
	if !remapped {
		t.Fatal("副本重映射缺失")
	}
	clone, ok := a5.Get(core.AssetID(newID))
	if !ok || clone.Host != "db.prod.example" || !strings.Contains(clone.Name, "（副本") {
		t.Fatalf("副本应带唯一名并保留包内内容: %+v", clone)
	}
	// 第二条资产的副本（同名不同 ID 冲突）也存在。
	newID2, remapped2 := report.Remapped["asset-b2c3d4e5f6a7b8c9d0e1f2a3"]
	if !remapped2 {
		t.Fatal("第二条资产副本重映射缺失")
	}
	if clone2, ok := a5.Get(core.AssetID(newID2)); !ok || clone2.Host != "db.test.example" {
		t.Fatalf("第二条资产副本不符: %+v", clone2)
	}
}

func TestApplyRequiresReplanAfterChange(t *testing.T) {
	pkg, _ := makePackage(t)
	target := t.TempDir()
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 目标在预检后变化（新增无关配置）。
	a, _ := openTargetStores(t, target)
	if err := a.Save(assets.Record{
		Name: "预检后新增", Environment: core.EnvTesting, Driver: core.DriverPostgres,
		Host: "late.example", Port: 5432, CredentialRef: "cred://late",
	}); err != nil {
		t.Fatal(err)
	}
	_, err = Apply(pkg, plan, target, ApplyOptions{})
	if err == nil || !core.IsKind(err, core.ErrState) || !strings.Contains(err.Error(), "重新预检") {
		t.Fatalf("目标变化后应要求重新预检: %v", err)
	}
	// 源包变化（换一个包）。
	other := *pkg
	other.Collections[0].Name = "另一个包"
	other.Manifest.PackageDigest = PackageDigest(&other)
	_, err = Apply(&other, plan, target, ApplyOptions{})
	if err == nil || !core.IsKind(err, core.ErrState) {
		t.Fatalf("包变化后应要求重新预检: %v", err)
	}
}

func TestApplySingleWriterLock(t *testing.T) {
	pkg, _ := makePackage(t)
	target := t.TempDir()
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 持有者持锁 → 拒绝（句柄独占语义）。
	lock, err := acquireImportLock(target)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Apply(pkg, plan, target, ApplyOptions{})
	if err == nil || !strings.Contains(err.Error(), "单写者") {
		t.Fatalf("持锁期间 Apply 应拒绝: %v", err)
	}
	if _, err := acquireImportLock(target); err == nil {
		t.Fatal("持锁期间再次获取锁应拒绝")
	}
	// 释放（仅当前持有者）→ 重新获取并成功。
	lock.release()
	lock2, err := acquireImportLock(target)
	if err != nil {
		t.Fatalf("释放后应可重新获取: %v", err)
	}
	lock2.release()
	if _, err := Apply(pkg, plan, target, ApplyOptions{}); err != nil {
		t.Fatalf("释放后 Apply 应成功: %v", err)
	}
}

func TestApplyFaultInjectionAndRecovery(t *testing.T) {
	pkg, _ := makePackage(t)
	target := t.TempDir()

	// 场景 1：暂存阶段注入失败 → 无任何变更。
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	injected := false
	_, err = Apply(pkg, plan, target, ApplyOptions{FaultInject: func(stage ApplyStage) error {
		injected = true
		return core.NewError(core.ErrState, "workspace.test", "注入中止", nil)
	}})
	if err == nil || !injected {
		t.Fatalf("StageStaged 注入应中止: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, AssetsFile)); !os.IsNotExist(err) {
		t.Fatal("暂存阶段中止后不应有任何变更")
	}

	// 场景 2：全部替换后注入失败 → 回滚到完整旧配置。
	if err := os.WriteFile(filepath.Join(target, AssetsFile), []byte(`{"version":1,"assets":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	plan2, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Apply(pkg, plan2, target, ApplyOptions{FaultInject: func(stage ApplyStage) error {
		if stage == StageRenamed {
			return core.NewError(core.ErrState, "workspace.test", "替换后注入中止", nil)
		}
		return nil
	}})
	if err == nil {
		t.Fatal("StageRenamed 注入应中止并回滚")
	}
	a, err := assets.Open(filepath.Join(target, AssetsFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.List()) != 0 {
		t.Fatalf("回滚后应看到完整旧配置（空资产）: %d", len(a.List()))
	}
	if _, err := os.Stat(filepath.Join(target, journalName)); !os.IsNotExist(err) {
		t.Fatal("回滚后日志应清理")
	}

	// 场景 3：模拟崩溃残留（staged 日志 + 已替换一半）→ RecoverPending 回滚。
	plan3, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(pkg, plan3, target, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	// 人为构造 staged 残留：新配置 + 备份 + staged 日志。
	newAssets := []byte(`{"version":1,"assets":[{"id":"asset-x1","name":"半提交","environment":"testing","driver":"postgres","host":"h","port":5432,"credentialRef":"c"}]}`)
	if err := os.WriteFile(filepath.Join(target, AssetsFile), newAssets, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, AssetsFile+backupSuffix), []byte(`{"version":1,"assets":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := importJournal{Version: 1, State: "staged", StageDir: filepath.Join(target, ".wspstage-fake"),
		Files: []journalFile{{Name: AssetsFile, TargetPath: filepath.Join(target, AssetsFile),
			BackupPath: filepath.Join(target, AssetsFile+backupSuffix), HadOriginal: true,
			OriginalSHA256: fileSHA256(filepath.Join(target, AssetsFile+backupSuffix))}}}
	jb, _ := json.MarshalIndent(journal, "", "  ")
	if err := os.WriteFile(filepath.Join(target, journalName), jb, 0o600); err != nil {
		t.Fatal(err)
	}
	rec, err := RecoverPending(target)
	if err != nil {
		t.Fatal(err)
	}
	if !rec.HadPendingImport || !rec.RolledBack {
		t.Fatalf("应回滚未完成导入: %+v", rec)
	}
	a2, err := assets.Open(filepath.Join(target, AssetsFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(a2.List()) != 0 {
		t.Fatalf("回滚后应为完整旧配置: %+v", a2.List())
	}

	// 场景 4：committed 残留 → 前滚保留新配置并清理。
	if err := os.WriteFile(filepath.Join(target, AssetsFile), newAssets, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, AssetsFile+backupSuffix), []byte(`{"version":1,"assets":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	journal.State = "committed"
	jb2, _ := json.MarshalIndent(journal, "", "  ")
	if err := os.WriteFile(filepath.Join(target, journalName), jb2, 0o600); err != nil {
		t.Fatal(err)
	}
	rec2, err := RecoverPending(target)
	if err != nil {
		t.Fatal(err)
	}
	if !rec2.RolledForward {
		t.Fatalf("committed 应前滚: %+v", rec2)
	}
	a3, err := assets.Open(filepath.Join(target, AssetsFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(a3.List()) != 1 {
		t.Fatalf("前滚后应保留新配置: %+v", a3.List())
	}
	if _, err := os.Stat(filepath.Join(target, AssetsFile+backupSuffix)); !os.IsNotExist(err) {
		t.Fatal("前滚后备份应清理")
	}
	if _, err := os.Stat(filepath.Join(target, journalName)); !os.IsNotExist(err) {
		t.Fatal("前滚后日志应清理")
	}
}
