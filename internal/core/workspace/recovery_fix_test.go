package workspace

// G89 · 冷启动恢复的入库回归：
//  1. 真实子进程三个中断位（首份备份前 / 两份备份之间 / 首个替换后），
//     冷启动恢复后 SHA256 对账、再次恢复幂等、重新导入成功；
//  2. 回滚部分成功后再失败可继续（材料保留、可重入、幂等）；
//  3. 提交标记写入失败显式返回并保留材料（冷启动回滚到旧配置）。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/assets"
)

func assetsOpenForCheck(dir string) (*assets.Store, error) {
	return assets.Open(filepath.Join(dir, AssetsFile))
}

func writeOldConfig(t *testing.T, target string) {
	t.Helper()
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	// 合法的最小旧配置（可经现有入口预检与重开）。
	if err := os.WriteFile(filepath.Join(target, AssetsFile),
		[]byte(`{"version":1,"assets":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, APIFile),
		[]byte(`{"version":2,"collections":[],"environments":[],"requests":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustSHA(t *testing.T, target string, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(target, name))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// runCrashSubprocess 在指定检查点以真实进程退出（70）中断导入。
func runCrashSubprocess(t *testing.T, pkgPath, target, crashStage string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run", "^TestRecoverySubprocessThreePositions$", "-test.v")
	cmd.Env = append(os.Environ(),
		"OPSTOOL_WS_CRASH_PKG="+pkgPath,
		"OPSTOOL_WS_CRASH_TARGET="+target,
		"OPSTOOL_WS_CRASH_STAGE="+crashStage,
	)
	runErr := cmd.Run()
	var code int
	if ee, ok := runErr.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if runErr != nil {
		t.Fatalf("helper 启动失败: %v", runErr)
	}
	if code != 70 {
		t.Fatalf("helper 应以 70 退出，实际 %d", code)
	}
}

// TestRecoverySubprocessThreePositions 覆盖三个真实中断位。
func TestRecoverySubprocessThreePositions(t *testing.T) {
	if stage := os.Getenv("OPSTOOL_WS_CRASH_STAGE"); stage != "" {
		// 子进程：加载包 → Apply → 在指定检查点真实退出（70）。
		pkg, err := LoadPackage(os.Getenv("OPSTOOL_WS_CRASH_PKG"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "helper load:", err)
			os.Exit(3)
		}
		target := os.Getenv("OPSTOOL_WS_CRASH_TARGET")
		plan, err := BuildPlan(pkg, target, nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "helper plan:", err)
			os.Exit(3)
		}
		_, _ = Apply(pkg, plan, target, ApplyOptions{FaultInject: func(s ApplyStage) error {
			if ApplyStage(stage) == s {
				os.Exit(70)
			}
			return nil
		}})
		fmt.Fprintln(os.Stderr, "helper apply returned")
		os.Exit(4)
	}

	pkg, pkgPath := makePackage(t)
	for _, crashStage := range []string{string(StageStaged), string(StageBackups), string(StageRenamed)} {
		t.Run("中断位="+crashStage, func(t *testing.T) {
			target := t.TempDir()
			writeOldConfig(t, target)
			before := map[string]string{}
			for _, name := range []string{AssetsFile, APIFile} {
				before[name] = mustSHA(t, target, name)
			}
			runCrashSubprocess(t, pkgPath, target, crashStage)

			// 冷启动恢复。
			rec, recoverErr := RecoverPending(target)
			if recoverErr != nil {
				t.Fatalf("冷启动恢复应成功（中断位 %s）: %v", crashStage, recoverErr)
			}
			// SHA256 对账：全部回到旧配置。
			for _, name := range []string{AssetsFile, APIFile} {
				if got := mustSHA(t, target, name); got != before[name] {
					t.Fatalf("恢复后 %s 与旧配置不一致（中断位 %s）", name, crashStage)
				}
			}
			// 再次恢复幂等（无残留日志）。
			rec2, err := RecoverPending(target)
			if err != nil {
				t.Fatalf("再次恢复应幂等成功: %v", err)
			}
			if rec2.HadPendingImport {
				t.Fatalf("第二次恢复不应再有未完成导入: %+v", rec2)
			}
			_ = rec
			// 重新导入成功。
			plan, err := BuildPlan(pkg, target, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Apply(pkg, plan, target, ApplyOptions{}); err != nil {
				t.Fatalf("恢复后重新导入应成功: %v", err)
			}
			a, err := assetsOpenForCheck(target)
			if err != nil {
				t.Fatal(err)
			}
			if len(a.List()) != len(pkg.Assets) {
				t.Fatalf("重新导入后资产数不符: %d ≠ %d", len(a.List()), len(pkg.Assets))
			}
		})
	}
}

// TestRollbackResumableAfterPartialRestore：恢复第一份成功后第二份失败
// → 材料全部保留 → 清除障碍后继续恢复成功 → 幂等。
func TestRollbackResumableAfterPartialRestore(t *testing.T) {
	dir := t.TempDir()
	staged := filepath.Join(dir, stagePrefix+"review")
	if err := os.Mkdir(staged, 0o700); err != nil {
		t.Fatal(err)
	}
	journal := importJournal{Version: 1, State: journalStateStaged, StageDir: staged}
	for _, name := range []string{AssetsFile, APIFile} {
		target := filepath.Join(dir, name)
		backup := target + backupSuffix
		if err := os.WriteFile(backup, []byte("old "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		if name == APIFile {
			if err := os.Mkdir(target, 0o700); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(target, []byte("new "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		// G91 夹具补齐证据：记录备份（= 原始内容）的摘要。
		journal.Files = append(journal.Files, journalFile{
			Name: name, TargetPath: target, BackupPath: backup, HadOriginal: true,
			OriginalSHA256: fileSHA256(backup),
		})
	}
	data, _ := json.Marshal(journal)
	if err := os.WriteFile(filepath.Join(dir, journalName), data, 0o600); err != nil {
		t.Fatal(err)
	}

	// 第一次恢复：第二份失败（目录障碍）。
	if _, err := RecoverPending(dir); err == nil {
		t.Fatal("第二份文件存在障碍应失败")
	}
	// 关键断言：第一份的备份必须保留（可重入）。
	if _, err := os.Stat(filepath.Join(dir, AssetsFile+backupSuffix)); err != nil {
		t.Fatal("部分回滚后第一份备份被提前删除")
	}
	// 障碍仍在时再次恢复：仍失败且材料仍完整（幂等失败）。
	if _, err := RecoverPending(dir); err == nil {
		t.Fatal("障碍未清除应继续失败")
	}
	if _, err := os.Stat(filepath.Join(dir, AssetsFile+backupSuffix)); err != nil {
		t.Fatal("重复失败后第一份备份仍应保留")
	}
	// 清除障碍 → 继续恢复成功。
	if err := os.RemoveAll(filepath.Join(dir, APIFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverPending(dir); err != nil {
		t.Fatalf("清除障碍后应继续恢复成功: %v", err)
	}
	for _, name := range []string{AssetsFile, APIFile} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != "old "+name {
			t.Fatalf("旧 %s 未完整恢复: %q %v", name, got, err)
		}
	}
	// 暂存与备份清理完成；再次恢复幂等。
	if _, err := os.Stat(filepath.Join(dir, AssetsFile+backupSuffix)); !os.IsNotExist(err) {
		t.Fatal("恢复完成后备份应清理")
	}
	if _, err := os.Stat(filepath.Join(dir, journalName)); !os.IsNotExist(err) {
		t.Fatal("恢复完成后日志应清理")
	}
	rec, err := RecoverPending(dir)
	if err != nil || rec.HadPendingImport {
		t.Fatalf("完成后重复调用应幂等: %+v %v", rec, err)
	}
}

// TestCommitMarkFailureRetainsMaterials：提交标记写入失败 → 显式错误 +
// 材料保留 → 冷启动回滚到旧配置 → 重新导入成功。
// replenishReadyJournalWithDigests 以中断前记录的原始摘要补齐有效
// ready 日志（G92 运维补证路径；完整镜像原日志——含其暂存目录，
// 使恢复能一并清理上次导入遗留的暂存材料）。
func replenishReadyJournalWithDigests(t *testing.T, dir string, origin importJournal) {
	t.Helper()
	replenished := importJournal{Version: 1, State: journalStateReady,
		StageDir: origin.StageDir, PackageDigest: origin.PackageDigest}
	for _, jf := range origin.Files {
		replenished.Files = append(replenished.Files, journalFile{
			Name: jf.Name, TargetPath: jf.TargetPath, StagedPath: jf.StagedPath,
			BackupPath: jf.BackupPath, HadOriginal: jf.HadOriginal,
			Skip: jf.Skip, OriginalSHA256: jf.OriginalSHA256,
		})
	}
	if err := writeJournalFile(filepath.Join(dir, journalName), replenished); err != nil {
		t.Fatal(err)
	}
}

func TestCommitMarkFailureRetainsMaterials(t *testing.T) {
	pkg, _ := makePackage(t)
	target := t.TempDir()
	writeOldConfig(t, target)
	before := map[string]string{}
	for _, name := range []string{AssetsFile, APIFile} {
		before[name] = mustSHA(t, target, name)
	}
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	journalPath := filepath.Join(target, journalName)
	var savedReadyJournal importJournal
	_, err = Apply(pkg, plan, target, ApplyOptions{FaultInject: func(stage ApplyStage) error {
		if stage == StageCommitMark {
			// 捕获 ready 日志（含原始摘要）供补证；随后模拟提交标记
			// 落盘失败：日志位置被目录占据。
			data, readErr := os.ReadFile(journalPath)
			if readErr != nil {
				return readErr
			}
			if err := json.Unmarshal(data, &savedReadyJournal); err != nil {
				return err
			}
			if rmErr := os.Remove(journalPath); rmErr != nil {
				return rmErr
			}
			return os.Mkdir(journalPath, 0o700)
		}
		return nil
	}})
	if err == nil || !core.IsKind(err, core.ErrState) || !strings.Contains(err.Error(), "提交标记写入失败") {
		t.Fatalf("提交标记写入失败应显式返回: %v", err)
	}
	// 恢复材料保留（ready 日志被目录占据 → 本地备份在位）。
	if _, err := os.Stat(filepath.Join(target, AssetsFile+backupSuffix)); err != nil {
		t.Fatal("提交标记失败后备份应保留")
	}
	// 冷启动：日志缺失 + 遗留备份 → 需人工确认（材料原样）。
	if _, recoverErr := RecoverPending(target); recoverErr == nil ||
		!strings.Contains(recoverErr.Error(), "需人工确认") {
		t.Fatalf("日志缺失遗留备份应需人工确认: %v", recoverErr)
	}
	// 运维补齐可信恢复证据：移除占据日志路径的目录，写入有效 ready
	// 日志 + 原始摘要（中断前内容）。
	if err := os.RemoveAll(journalPath); err != nil {
		t.Fatal(err)
	}
	replenishReadyJournalWithDigests(t, target, savedReadyJournal)
	rec, err := RecoverPending(target)
	if err != nil {
		t.Fatalf("补齐证据后恢复应成功: %v", err)
	}
	if !rec.RolledBack {
		t.Fatalf("应回滚到旧配置: %+v", rec)
	}
	for _, name := range []string{AssetsFile, APIFile} {
		if got := mustSHA(t, target, name); got != before[name] {
			t.Fatalf("回滚后 %s 与旧配置不一致", name)
		}
	}
	// 重新导入成功。
	plan2, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(pkg, plan2, target, ApplyOptions{}); err != nil {
		t.Fatalf("重新导入应成功: %v", err)
	}
}
