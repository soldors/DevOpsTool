package workspace

// G91 · 恢复证据完整性的入库回归：
//  1. 损坏备份拒绝恢复（目标不动、材料保留），第二份损坏时第一份也
//     保持原样；
//  2. 旧格式日志推断式回滚移除——目标与暂存不同不构成恢复证据；
//  3. 无日志的遗留材料守卫——仅有备份/日志损坏/无遗留材料三态。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// replenishJournal 为目标工作区补齐可信恢复证据：以当前目标内容为
// 原始内容写入有效 ready 日志（含逐文件摘要）。
func replenishJournal(t *testing.T, dir string, names []string) {
	t.Helper()
	stageDir, err := os.MkdirTemp(dir, stagePrefix)
	if err != nil {
		t.Fatal(err)
	}
	journal := importJournal{Version: 1, State: journalStateReady, StageDir: stageDir}
	for _, name := range names {
		target := filepath.Join(dir, name)
		journal.Files = append(journal.Files, journalFile{
			Name: name, TargetPath: target, StagedPath: filepath.Join(stageDir, name),
			BackupPath: target + backupSuffix, HadOriginal: true,
			OriginalSHA256: fileSHA256(target),
		})
	}
	if err := writeJournalFile(filepath.Join(dir, journalName), journal); err != nil {
		t.Fatal(err)
	}
}

func hexSum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// TestRecoveryRejectsCorruptBackupKeepsFirstTarget：两份备份中第二份
// 损坏 → 全部材料核验失败，第一份目标也保持原样（零写入）。
func TestRecoveryRejectsCorruptBackupKeepsFirstTarget(t *testing.T) {
	dir := t.TempDir()
	stageDir, err := os.MkdirTemp(dir, stagePrefix)
	if err != nil {
		t.Fatal(err)
	}
	journal := importJournal{Version: 1, State: journalStateReady, StageDir: stageDir}
	for _, name := range []string{AssetsFile, APIFile} {
		target := filepath.Join(dir, name)
		backup := target + backupSuffix
		if err := os.WriteFile(target, []byte("uncommitted "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		original := "original " + name
		if name == APIFile {
			original = "original " + name + " corrupted" // 第二份备份内容与摘要不符
		}
		if err := os.WriteFile(backup, []byte(original), 0o600); err != nil {
			t.Fatal(err)
		}
		journal.Files = append(journal.Files, journalFile{
			Name: name, TargetPath: target, BackupPath: backup, HadOriginal: true,
			OriginalSHA256: hexSum([]byte("original " + name)),
		})
	}
	if err := writeJournalFile(filepath.Join(dir, journalName), journal); err != nil {
		t.Fatal(err)
	}
	before := map[string]string{} // 路径 → SHA256
	var watchPaths []string
	for _, name := range []string{AssetsFile, APIFile} {
		watchPaths = append(watchPaths,
			filepath.Join(dir, name), filepath.Join(dir, name+backupSuffix))
	}
	for _, p := range watchPaths {
		before[p] = sha256File(t, p)
	}
	if _, err := RecoverPending(dir); err == nil || !strings.Contains(err.Error(), "恢复未完成") {
		t.Fatalf("损坏备份应拒绝恢复: %v", err)
	}
	// SHA256 对照：目标与材料全部保持原样（第一份未被恢复、备份未删）。
	for p, want := range before {
		if got := sha256File(t, p); got != want {
			t.Fatalf("拒绝恢复后 %s 被改动", p)
		}
	}
	if _, statErr := os.Stat(filepath.Join(dir, journalName)); statErr != nil {
		t.Fatal("日志必须保留")
	}
	// 修复第二份备份（使其与记载摘要一致）→ 恢复继续并核对全部 SHA256。
	if err := os.WriteFile(filepath.Join(dir, APIFile+backupSuffix), []byte("original "+APIFile), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverPending(dir); err != nil {
		t.Fatalf("备份修复后应继续恢复: %v", err)
	}
	for _, name := range []string{AssetsFile, APIFile} {
		if got := sha256File(t, filepath.Join(dir, name)); got != hexSum([]byte("original "+name)) {
			t.Fatalf("恢复后 %s SHA256 与原始内容不符", name)
		}
	}
}

// TestLegacyJournalRequiresManualConfirmation：旧格式日志（无摘要）在
// 备份在场与备份缺失两种形态下都需人工确认，文件保持原样；
// 提供可信原始摘要后成功续作。
func TestLegacyJournalRequiresManualConfirmation(t *testing.T) {
	// 备份在场 + 无摘要：需人工确认（不从备份自身推断证据）。
	dir := t.TempDir()
	stageDir, err := os.MkdirTemp(dir, stagePrefix)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, AssetsFile)
	backup := target + backupSuffix
	if err := os.WriteFile(target, []byte("third distinct contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, []byte("unverified backup bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stageDir, AssetsFile), []byte("planned new contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := importJournal{Version: 1, State: journalStateStaged, StageDir: stageDir}
	journal.Files = append(journal.Files, journalFile{
		Name: AssetsFile, TargetPath: target, StagedPath: filepath.Join(stageDir, AssetsFile),
		BackupPath: backup, HadOriginal: true,
	})
	if err := writeJournalFile(filepath.Join(dir, journalName), journal); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverPending(dir); err == nil || !strings.Contains(err.Error(), "人工确认") {
		t.Fatalf("旧格式日志应返回需人工确认: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "third distinct contents" {
		t.Fatalf("需人工确认时目标被改动: %q", got)
	}
	// 备份缺失 + 无摘要：同样需人工确认。
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverPending(dir); err == nil || !strings.Contains(err.Error(), "人工确认") {
		t.Fatalf("备份缺失且无摘要应需人工确认: %v", err)
	}
	// 提供可信原始摘要（重写日志）→ 成功续作。
	journal.Files[0].OriginalSHA256 = hexSum([]byte("third distinct contents"))
	if err := writeJournalFile(filepath.Join(dir, journalName), journal); err != nil {
		t.Fatal(err)
	}
	rec, err := RecoverPending(dir)
	if err != nil {
		t.Fatalf("提供可信摘要后应成功续作: %v", err)
	}
	if !rec.RolledBack {
		t.Fatalf("应报告回滚完成: %+v", rec)
	}
}

// TestGuardRecognizesLegacyMaterialsWithoutJournal：无日志的遗留材料
// 三态——仅有备份、日志损坏、无遗留材料。
func TestGuardRecognizesLegacyMaterialsWithoutJournal(t *testing.T) {
	pkg, _ := makePackage(t)
	const originalAssets = `{"version":1,"assets":[]}`

	// 状态 1：仅有遗留备份（无日志）→ BuildPlan 提示 + Apply 拒绝零变更。
	dir1 := t.TempDir()
	target1 := filepath.Join(dir1, "ws")
	if err := os.MkdirAll(target1, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target1, AssetsFile), []byte(originalAssets), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target1, AssetsFile+backupSuffix), []byte(originalAssets), 0o600); err != nil {
		t.Fatal(err)
	}
	plan1, err := BuildPlan(pkg, target1, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !plan1.PendingRecovery {
		t.Fatal("仅有遗留备份应标记待恢复")
	}
	staged1 := false
	if _, applyErr := Apply(pkg, plan1, target1, ApplyOptions{FaultInject: func(stage ApplyStage) error {
		if stage == StageStaged {
			staged1 = true
		}
		return nil
	}}); applyErr == nil || !strings.Contains(applyErr.Error(), "需先恢复") {
		t.Fatalf("遗留备份应拒绝新导入: %v", applyErr)
	}
	if staged1 {
		t.Fatal("拒绝时不得进入 StageStaged")
	}
	if fileSHA256(filepath.Join(target1, AssetsFile+backupSuffix)) != fileSHA256(filepath.Join(target1, AssetsFile)) {
		t.Fatal("遗留备份被改动")
	}
	// 恢复：无日志 + 遗留材料 → 需人工确认（材料原样）；补齐可信证据
	// （有效 ready 日志 + 原始摘要）后恢复成功。
	if _, recoverErr := RecoverPending(target1); recoverErr == nil || !strings.Contains(recoverErr.Error(), "需人工确认") {
		t.Fatalf("无日志遗留材料应需人工确认: %v", recoverErr)
	}
	if fileSHA256(filepath.Join(target1, AssetsFile+backupSuffix)) != fileSHA256(filepath.Join(target1, AssetsFile)) {
		t.Fatal("需人工确认后遗留备份被改动")
	}
	replenishJournal(t, target1, []string{AssetsFile})
	if _, err := RecoverPending(target1); err != nil {
		t.Fatalf("补齐证据后恢复应成功: %v", err)
	}
	plan1b, err := BuildPlan(pkg, target1, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan1b.PendingRecovery {
		t.Fatal("恢复后不应再有待恢复状态")
	}
	if _, err := Apply(pkg, plan1b, target1, ApplyOptions{}); err != nil {
		t.Fatalf("恢复后导入应成功: %v", err)
	}

	// 状态 2：日志损坏（+ 遗留备份）→ Apply 拒绝；恢复返回需人工确认，
	// 补齐有效日志与摘要后恢复成功。
	dir2 := t.TempDir()
	target2 := filepath.Join(dir2, "ws")
	if err := os.MkdirAll(target2, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target2, AssetsFile), []byte(originalAssets), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target2, AssetsFile+backupSuffix), []byte(originalAssets), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target2, journalName), []byte("{corrupted journal"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan2, err := BuildPlan(pkg, target2, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !plan2.PendingRecovery {
		t.Fatal("损坏日志应标记待恢复")
	}
	if _, applyErr := Apply(pkg, plan2, target2, ApplyOptions{}); applyErr == nil || !strings.Contains(applyErr.Error(), "需先恢复") {
		t.Fatalf("损坏日志应拒绝新导入: %v", applyErr)
	}
	if fileSHA256(filepath.Join(target2, AssetsFile)) != hexSum([]byte(originalAssets)) {
		t.Fatal("损坏日志状态下目标被改动")
	}
	if _, recoverErr := RecoverPending(target2); recoverErr == nil || !strings.Contains(recoverErr.Error(), "需人工确认") {
		t.Fatalf("损坏日志应需人工确认: %v", recoverErr)
	}
	if _, statErr := os.Stat(filepath.Join(target2, journalName)); statErr != nil {
		t.Fatal("损坏日志必须保留（恢复材料）")
	}
	// 补齐有效日志与原始摘要 → 恢复成功。
	replenishJournal(t, target2, []string{AssetsFile})
	if _, err := RecoverPending(target2); err != nil {
		t.Fatalf("补齐证据后恢复应成功: %v", err)
	}
	plan2b, err := BuildPlan(pkg, target2, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(pkg, plan2b, target2, ApplyOptions{}); err != nil {
		t.Fatalf("恢复后导入应成功: %v", err)
	}

	// 状态 3：无遗留材料 → BuildPlan 无待恢复、Apply 正常开始。
	dir3 := t.TempDir()
	target3 := filepath.Join(dir3, "ws")
	if err := os.MkdirAll(target3, 0o700); err != nil {
		t.Fatal(err)
	}
	plan3, err := BuildPlan(pkg, target3, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan3.PendingRecovery {
		t.Fatal("无遗留材料不应标记待恢复")
	}
	began := false
	if _, applyErr := Apply(pkg, plan3, target3, ApplyOptions{FaultInject: func(stage ApplyStage) error {
		if stage == StageStaged {
			began = true
		}
		return errors.New("stop")
	}}); applyErr == nil || !began {
		t.Fatalf("无遗留材料时导入应正常进入暂存: %v", applyErr)
	}
}
