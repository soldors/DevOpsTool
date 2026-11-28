package workspace

// G90 · 冷启动证据链与待恢复事务守卫的入库回归：
//  1. 备份缺失时的证据链——原始摘要一致才允许结束回滚；目标仍是
//     新内容/旧格式证据不足 → "恢复未完成"并保留全部材料；补回有效
//     备份后可继续恢复并核对全部文件 SHA256；
//  2. 存在待恢复事务时，新 Apply 不得进入 StageStaged，材料 SHA256
//     不变；RecoverPending 完成后重新预检并导入成功。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fabricateReadyJournal 组装一个 ready 日志（可指定是否记录原始摘要）。
func fabricateReadyJournal(t *testing.T, dir string, withDigest bool, targetContent, originalContent string) importJournal {
	t.Helper()
	stageDir, err := os.MkdirTemp(dir, stagePrefix)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, AssetsFile)
	if err := os.WriteFile(target, []byte(targetContent), 0o600); err != nil {
		t.Fatal(err)
	}
	jf := journalFile{
		Name: AssetsFile, TargetPath: target,
		StagedPath: filepath.Join(stageDir, AssetsFile), // 暂存文件不存在（模拟缺失）
		BackupPath: target + backupSuffix, HadOriginal: true,
	}
	if withDigest {
		if err := os.WriteFile(jf.StagedPath, []byte(targetContent), 0o600); err != nil {
			t.Fatal(err) // 暂存文件在场（与目标相同的新内容）
		}
		sum := sha256.Sum256([]byte(originalContent))
		jf.OriginalSHA256 = hex.EncodeToString(sum[:])
	}
	journal := importJournal{Version: 1, State: journalStateReady, StageDir: stageDir}
	journal.Files = append(journal.Files, jf)
	if err := writeJournalFile(filepath.Join(dir, journalName), journal); err != nil {
		t.Fatal(err)
	}
	return journal
}

func sha256SumBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// TestRollbackMissingBackupEvidenceChain：备份缺失时按证据链处置。
func TestRollbackMissingBackupEvidenceChain(t *testing.T) {
	const newContent = "new uncommitted assets"
	const oldContent = "original committed assets"

	// a) 记录了原始摘要、目标仍是新内容、备份缺失 → 拒绝并保留材料。
	dir := t.TempDir()
	fabricateReadyJournal(t, dir, true, newContent, oldContent)
	report, err := RecoverPending(dir)
	if err == nil || !strings.Contains(err.Error(), "恢复未完成") {
		t.Fatalf("目标仍为新内容应拒绝完成回滚: report=%+v err=%v", report, err)
	}
	if report != nil && report.RolledBack {
		t.Fatal("不得报告 RolledBack")
	}
	if _, statErr := os.Stat(filepath.Join(dir, journalName)); statErr != nil {
		t.Fatal("日志必须保留（恢复材料）")
	}

	// b) 目标已恢复为原始内容（摘要一致）→ 允许续作完成回滚。
	if err := os.WriteFile(filepath.Join(dir, AssetsFile), []byte(oldContent), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, err := RecoverPending(dir)
	if err != nil {
		t.Fatalf("摘要一致应允许续作: %v", err)
	}
	if !rec.RolledBack {
		t.Fatalf("应报告回滚完成: %+v", rec)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, AssetsFile)); string(got) != oldContent {
		t.Fatalf("旧内容应原样: %q", got)
	}
	if _, statErr := os.Stat(filepath.Join(dir, journalName)); !os.IsNotExist(statErr) {
		t.Fatal("完成回滚后日志应清理")
	}

	// c) 旧格式日志（无摘要证据）+ 备份缺失 + 目标为新内容 → 证据不足拒绝。
	dir2 := t.TempDir()
	fabricateReadyJournal(t, dir2, false, newContent, oldContent)
	if _, err := RecoverPending(dir2); err == nil || !strings.Contains(err.Error(), "恢复未完成") {
		t.Fatalf("旧格式日志证据不足应拒绝: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir2, journalName)); statErr != nil {
		t.Fatal("证据不足时日志必须保留")
	}

	// d) 补回有效备份并提供可信原始摘要 → 恢复继续并核对 SHA256。
	// （先重写日志：记录原始摘要作为可信证据，再补回与之一致的备份。）
	journal2WithDigest := fabricateReadyJournal(t, dir2, true, newContent, oldContent)
	_ = journal2WithDigest
	backup := filepath.Join(dir2, AssetsFile+backupSuffix)
	if err := os.WriteFile(backup, []byte(oldContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverPending(dir2); err != nil {
		t.Fatalf("补回备份后应继续恢复: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir2, AssetsFile))
	if err != nil || string(got) != oldContent {
		t.Fatalf("恢复后应为旧内容: %q %v", got, err)
	}
	if got2 := fileSHA256(filepath.Join(dir2, AssetsFile)); got2 != sha256SumBytes([]byte(oldContent)) {
		t.Fatal("恢复后 SHA256 应与旧内容一致")
	}
}

// TestApplyRefusesWhenRecoveryPending：存在待恢复事务时新导入不得开始，
// 材料 SHA256 不变；RecoverPending 完成后重新预检并导入成功。
func TestApplyRefusesWhenRecoveryPending(t *testing.T) {
	pkg, _ := makePackage(t)
	target := sampleSource(t)

	// 构造合法的上一次导入残局：ready 日志 + 备份 + 暂存目录。
	stageDir, err := os.MkdirTemp(target, stagePrefix)
	if err != nil {
		t.Fatal(err)
	}
	assetsPath := filepath.Join(target, AssetsFile)
	backup := assetsPath + backupSuffix
	if err := copyFile(assetsPath, backup); err != nil {
		t.Fatal(err)
	}
	journal := importJournal{Version: 1, State: journalStateReady, StageDir: stageDir}
	journal.Files = append(journal.Files, journalFile{
		Name: AssetsFile, TargetPath: assetsPath, StagedPath: filepath.Join(stageDir, AssetsFile),
		BackupPath: backup, HadOriginal: true, OriginalSHA256: fileSHA256(assetsPath),
	})
	if err := writeJournalFile(filepath.Join(target, journalName), journal); err != nil {
		t.Fatal(err)
	}
	beforeJournal, err := os.ReadFile(filepath.Join(target, journalName))
	if err != nil {
		t.Fatal(err)
	}
	beforeBackup := fileSHA256(backup)

	// BuildPlan 只读展示待恢复状态。
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.PendingRecovery {
		t.Fatal("BuildPlan 应展示待恢复状态")
	}

	// 新导入：不得进入 StageStaged（零变更拒绝）。
	newImportStarted := false
	_, applyErr := Apply(pkg, plan, target, ApplyOptions{FaultInject: func(stage ApplyStage) error {
		if stage == StageStaged {
			newImportStarted = true
		}
		return nil
	}})
	if applyErr == nil || !strings.Contains(applyErr.Error(), "需先恢复") {
		t.Fatalf("待恢复事务应拒绝新导入: %v", applyErr)
	}
	if newImportStarted {
		t.Fatal("新导入不得进入 StageStaged")
	}
	// 材料 SHA256 不变。
	afterJournal, err := os.ReadFile(filepath.Join(target, journalName))
	if err != nil || string(afterJournal) != string(beforeJournal) {
		t.Fatal("旧日志被改动")
	}
	if fileSHA256(backup) != beforeBackup {
		t.Fatal("备份被改动")
	}

	// RecoverPending 完成恢复 → 重新预检 → 导入成功。
	rec, err := RecoverPending(target)
	if err != nil {
		t.Fatalf("恢复应成功: %v", err)
	}
	if !rec.RolledBack {
		t.Fatalf("应回滚到旧配置: %+v", rec)
	}
	if fileSHA256(assetsPath) != journal.Files[0].OriginalSHA256 {
		t.Fatal("恢复后目标应与原始摘要一致")
	}
	plan2, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan2.PendingRecovery {
		t.Fatal("恢复后不应再有待恢复状态")
	}
	if _, err := Apply(pkg, plan2, target, ApplyOptions{}); err != nil {
		t.Fatalf("恢复后重新导入应成功: %v", err)
	}
}
