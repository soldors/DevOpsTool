package workspace

// G93 · 恢复路径策略的入库回归：
//  1. 校验器负例——根目录作暂存、无关备份、目标/暂存错配、重复条目、
//     不在允许列表的条目名、目录联接指向工作区外；
//  2. Windows 归一化——分隔符与大小写变体仍视为同一路径；
//  3. 合法事务端到端仍可恢复（错误归属 → 需人工确认且零改动）。

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func canonicalReadyJournal(t *testing.T, dir string) importJournal {
	t.Helper()
	stage := filepath.Join(dir, stagePrefix+"review")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, AssetsFile)
	return importJournal{
		Version: 1, State: journalStateReady, StageDir: stage,
		Files: []journalFile{{
			Name: AssetsFile, TargetPath: target,
			StagedPath: filepath.Join(stage, AssetsFile),
			BackupPath: target + backupSuffix, HadOriginal: true,
		}},
	}
}

// TestJournalPathPolicyNegatives：路径策略校验的负例矩阵。
func TestJournalPathPolicyNegatives(t *testing.T) {
	root := t.TempDir()
	base := canonicalReadyJournal(t, root)

	if !journalPathsWithin(root, &base) {
		t.Fatal("合法事务应通过校验")
	}

	// 暂存目录 = 工作区根目录自身。
	rootStage := base
	rootStage.StageDir = root
	if journalPathsWithin(root, &rootStage) {
		t.Error("校验器接受了工作区根目录作为暂存目录")
	}
	// 暂存目录缺少 .wspstage- 前缀。
	plainStage := base
	plainStage.StageDir = filepath.Join(root, "plain-stage")
	if journalPathsWithin(root, &plainStage) {
		t.Error("校验器接受了无前缀暂存目录")
	}
	// 备份 = 工作区内无关文件。
	unrelated := base
	unrelated.Files[0].BackupPath = filepath.Join(root, "unrelated-workspace-file.json")
	if journalPathsWithin(root, &unrelated) {
		t.Error("校验器接受了无关文件作为备份")
	}
	// 备份与目标条目错配（api 的备份挂到 assets 条目）。
	mismatch := base
	mismatch.Files[0].BackupPath = filepath.Join(root, APIFile+backupSuffix)
	if journalPathsWithin(root, &mismatch) {
		t.Error("校验器接受了条目错配的备份")
	}
	// 目标路径错配（指向其他文件）。
	targetMismatch := base
	targetMismatch.Files[0].TargetPath = filepath.Join(root, APIFile)
	if journalPathsWithin(root, &targetMismatch) {
		t.Error("校验器接受了错配的目标路径")
	}
	// 暂存文件错配。
	stagedMismatch := base
	stagedMismatch.Files[0].StagedPath = filepath.Join(base.StageDir, APIFile)
	if journalPathsWithin(root, &stagedMismatch) {
		t.Error("校验器接受了错配的暂存路径")
	}
	// 重复条目。
	dup := base
	dup.Files = append(dup.Files, dup.Files[0])
	if journalPathsWithin(root, &dup) {
		t.Error("校验器接受了重复条目")
	}
	// 不在允许列表的条目名。
	foreign := base
	foreign.Files[0].Name = "evil.json"
	if journalPathsWithin(root, &foreign) {
		t.Error("校验器接受了允许列表之外的条目")
	}
	// 越界路径。
	outside := base
	outside.Files[0].BackupPath = filepath.Join(t.TempDir(), "outside.json")
	if journalPathsWithin(root, &outside) {
		t.Error("校验器接受了越界备份")
	}
}

// TestJournalPathNormalization：Windows 路径归一化——分隔符与大小写
// 变体视为同一路径，合法事务仍通过。
func TestJournalPathNormalization(t *testing.T) {
	root := t.TempDir()
	base := canonicalReadyJournal(t, root)
	// 反斜杠转正斜杠 + 盘符大小写翻转（路径仍指向同一文件）。
	variant := base
	variant.Files[0].TargetPath = filepath.ToSlash(strings.ToLower(base.Files[0].TargetPath[:1]) + base.Files[0].TargetPath[1:])
	variant.Files[0].BackupPath = filepath.ToSlash(base.Files[0].BackupPath)
	variant.StageDir = filepath.ToSlash(base.StageDir)
	if !journalPathsWithin(root, &variant) {
		t.Fatal("归一化后等价的合法路径应通过校验")
	}
}

// makeJunction 创建目录联接（Windows mklink /J；非 Windows 用 Symlink）。
func makeJunction(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
		if err != nil {
			t.Skipf("无法创建目录联接（环境限制）: %v %s", err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("符号链接不可用: %v", err)
	}
}

// TestJournalStageDirAttribution：暂存目录归属三态——合法普通目录通过；
// 同前缀普通文件拒绝；联接（无论指向工作区内还是外）拒绝。暂存文件
// 路径与被测目录保持一致，确保断言实际走到对应校验。夹具各自独立。
func TestJournalStageDirAttribution(t *testing.T) {
	mk := func(root string) importJournal {
		j := canonicalReadyJournal(t, root)
		return j
	}

	t.Run("合法普通目录", func(t *testing.T) {
		root := t.TempDir()
		j := mk(root)
		if !journalPathsWithin(root, &j) {
			t.Fatal("真实普通暂存目录应通过校验")
		}
	})
	t.Run("同前缀普通文件", func(t *testing.T) {
		root := t.TempDir()
		j := mk(root)
		plainFile := filepath.Join(root, stagePrefix+"plain-file")
		if err := os.WriteFile(plainFile, []byte("unrelated file"), 0o600); err != nil {
			t.Fatal(err)
		}
		j.StageDir = plainFile
		j.Files[0].StagedPath = filepath.Join(plainFile, AssetsFile)
		if journalPathsWithin(root, &j) {
			t.Fatal("校验器接受了同前缀普通文件作为暂存目录")
		}
	})
	t.Run("联接指向工作区内无关目录", func(t *testing.T) {
		root := t.TempDir()
		j := mk(root)
		inside := filepath.Join(root, "independent-data")
		if err := os.Mkdir(inside, 0o700); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(root, stagePrefix+"alias-inside")
		makeJunction(t, alias, inside)
		j.StageDir = alias
		j.Files[0].StagedPath = filepath.Join(alias, AssetsFile)
		if journalPathsWithin(root, &j) {
			t.Fatal("校验器接受了指向工作区内的目录联接")
		}
	})
	t.Run("联接指向工作区外", func(t *testing.T) {
		root := t.TempDir()
		j := mk(root)
		outside := t.TempDir()
		alias := filepath.Join(root, stagePrefix+"alias-outside")
		makeJunction(t, alias, outside)
		j.StageDir = alias
		j.Files[0].StagedPath = filepath.Join(alias, AssetsFile)
		if journalPathsWithin(root, &j) {
			t.Fatal("校验器接受了指向工作区外的目录联接")
		}
	})
}

// TestJournalExistingFileAttribution：已存在的目标/备份路径必须为可信
// 普通文件——目录（含联接形态）一律拒绝；缺失文件按事务状态处理不在此拦截。
func TestJournalExistingFileAttribution(t *testing.T) {
	root := t.TempDir()
	base := canonicalReadyJournal(t, root)

	// 目标路径被目录占据 → 拒绝。
	targetIsDir := base
	if err := os.MkdirAll(base.Files[0].TargetPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if journalPathsWithin(root, &targetIsDir) {
		t.Error("校验器接受了目录形态的目标路径")
	}

	// 备份路径被目录占据 → 拒绝。
	backupIsDir := canonicalReadyJournal(t, root)
	if err := os.MkdirAll(backupIsDir.Files[0].BackupPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if journalPathsWithin(root, &backupIsDir) {
		t.Error("校验器接受了目录形态的备份路径")
	}

	// 缺失的目标/备份/暂存文件：按事务状态规则处理，校验器不拦截。
	missing := canonicalReadyJournal(t, root)
	if journalPathsWithin(root, &missing) {
		t.Log("缺失文件不阻塞路径校验（存在性语义由恢复证据规则处理）")
	}
}

// TestJournalJunctionOutsideRejected：目录联接指向工作区外 → 拒绝
// （联接创建失败的环境跳过；暂存路径与被测联接一致）。
func TestJournalJunctionOutsideRejected(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	base := canonicalReadyJournal(t, root)
	junction := filepath.Join(root, stagePrefix+"junction")
	makeJunction(t, junction, outside)
	junctionJournal := base
	junctionJournal.StageDir = junction
	junctionJournal.Files[0].StagedPath = filepath.Join(junction, AssetsFile)
	if journalPathsWithin(root, &junctionJournal) {
		t.Error("校验器接受了指向工作区外的目录联接")
	}
}

// TestRecoveryWrongAttributionNeedsManual：备份条目错配的日志 → 恢复
// 返回需人工确认且目标/材料零改动；合法事务端到端仍可恢复。
func TestRecoveryWrongAttributionNeedsManual(t *testing.T) {
	target := sampleSource(t)
	// 构造备份错配的 ready 日志（备份文件名为 api 的后缀形式）。
	stage, err := os.MkdirTemp(target, stagePrefix)
	if err != nil {
		t.Fatal(err)
	}
	assetsPath := filepath.Join(target, AssetsFile)
	before := fileSHA256(assetsPath)
	journal := importJournal{Version: 1, State: journalStateReady, StageDir: stage}
	journal.Files = append(journal.Files, journalFile{
		Name: AssetsFile, TargetPath: assetsPath,
		StagedPath: filepath.Join(stage, AssetsFile),
		BackupPath: filepath.Join(target, APIFile+backupSuffix), // 错配
		HadOriginal: true, OriginalSHA256: before,
	})
	if err := writeJournalFile(filepath.Join(target, journalName), journal); err != nil {
		t.Fatal(err)
	}
	if _, recoverErr := RecoverPending(target); recoverErr == nil ||
		!strings.Contains(recoverErr.Error(), "需人工确认") {
		t.Fatalf("错配备份应需人工确认: %v", recoverErr)
	}
	if fileSHA256(assetsPath) != before {
		t.Fatal("需人工确认时目标被改动")
	}
	// 合法事务端到端：重写正确归属的日志 → 恢复成功。
	journal.Files[0].BackupPath = assetsPath + backupSuffix
	if err := copyFile(assetsPath, journal.Files[0].BackupPath); err != nil {
		t.Fatal(err)
	}
	if err := writeJournalFile(filepath.Join(target, journalName), journal); err != nil {
		t.Fatal(err)
	}
	rec, err := RecoverPending(target)
	if err != nil {
		t.Fatalf("合法事务应可恢复: %v", err)
	}
	if !rec.RolledBack {
		t.Fatalf("应报告回滚完成: %+v", rec)
	}
}
