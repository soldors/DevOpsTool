package workspace

// G88 · 未完成导入的恢复：与 Apply 共用排他保护。
//
// 契约：
//   - RecoverPending 与 Apply 使用同一套原子锁与所有权规则：活跃导入
//     期间调用恢复返回"工作区忙"，日志、锁、暂存与目标文件保持原样；
//   - 进程中断后锁陈旧 → 安全接管并恢复；锁仅由当前持有者释放；
//   - 日志中的路径必须位于当前工作区内（防异常路径），越界按未知
//     状态以本地备份回退处理；
//   - staged（含日志缺失但暂存/备份残留）：回滚 → 完整旧配置；
//     committed：前滚 → 完整新配置。

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"opstool/internal/core"
)

// RecoveryReport 描述一次恢复的观察与动作。
type RecoveryReport struct {
	HadPendingImport bool           `json:"hadPendingImport"`
	RolledForward    bool           `json:"rolledForward,omitempty"`
	RolledBack       bool           `json:"rolledBack,omitempty"`
	Files            []RecoveryFile `json:"files,omitempty"`
	Notes            []string       `json:"notes,omitempty"`
}

// RecoveryFile 描述单个文件的恢复动作。
type RecoveryFile struct {
	Name   string `json:"name"`
	Action string `json:"action"` // kept-new / restored-old / removed-partial
}

// RecoverPending 恢复目标工作区中未完成的导入；无待恢复导入时返回
// 空报告（幂等，可安全地在每次打开时调用）。
// 活跃导入期间（Apply 持锁）返回"工作区忙"，不改动任何状态。
func RecoverPending(dir string) (*RecoveryReport, error) {
	lock, err := acquireImportLock(dir)
	if err != nil {
		// 活跃导入持有锁：零副作用返回忙。
		return nil, core.NewError(core.ErrState, "workspace.recover",
			"工作区忙（导入进行中），请稍后再试或先结束当前导入", nil)
	}
	defer lock.release()
	return recoverLocked(dir)
}

// recoverLocked 在持有锁的前提下执行恢复（路径限定在 dir 内）。
func recoverLocked(dir string) (*RecoveryReport, error) {
	report := &RecoveryReport{}
	journalPath := filepath.Join(dir, journalName)
	data, err := os.ReadFile(journalPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// 无日志：清理孤儿暂存目录（幂等整理；锁由本调用持有并释放）。
		removeStaleStageDirs(dir)
		return report, nil
	case err != nil:
		return nil, core.NewError(core.ErrStorage, "workspace.recover", "无法读取导入日志", err)
	}
	var journal importJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		// 日志损坏：按本地备份回退处理。
		report.Notes = append(report.Notes, "导入日志损坏，按回滚处理")
		rep, rbErr := rollbackByBackups(dir)
		if rep != nil {
			report.Files = rep.Files
			report.HadPendingImport = rep.HadPendingImport
		}
		return report, rbErr
	}
	// G88：日志引用的路径必须都在当前工作区内（防异常路径）；越界
	// 一律按未知状态以本地备份回退，不访问工作区外的任何路径。
	if !journalPathsWithin(dir, &journal) {
		report.Notes = append(report.Notes, "导入日志含工作区外路径，按本地备份回退")
		rep, rbErr := rollbackByBackups(dir)
		if rep != nil {
			report.Files = rep.Files
			report.HadPendingImport = rep.HadPendingImport
		}
		os.Remove(journalPath)
		return report, rbErr
	}
	switch journal.State {
	case "committed":
		// 前滚：新配置已完整落盘，清理备份与暂存。
		for _, jf := range journal.Files {
			if jf.BackupPath != "" {
				os.Remove(jf.BackupPath)
			}
			report.Files = append(report.Files, RecoveryFile{Name: jf.Name, Action: "kept-new"})
		}
		os.RemoveAll(journal.StageDir)
		os.Remove(journalPath)
		report.HadPendingImport = true
		report.RolledForward = true
		return report, nil
	case "staged":
		if err := rollbackByJournal(&journal); err != nil {
			// 回滚失败：保留日志与备份（冷启动可重试恢复），显式返回。
			return nil, core.NewError(core.ErrStorage, "workspace.recover",
				"恢复未完成（回滚失败），已保留导入日志与备份，可重新恢复", err)
		}
		report.HadPendingImport = true
		report.RolledBack = true
		for _, jf := range journal.Files {
			action := "restored-old"
			if !jf.HadOriginal {
				action = "removed-partial"
			}
			report.Files = append(report.Files, RecoveryFile{Name: jf.Name, Action: action})
		}
		os.RemoveAll(journal.StageDir)
		os.Remove(journalPath)
		return report, nil
	default:
		report.Notes = append(report.Notes, "导入日志状态未知，按回滚处理")
		rep, rbErr := rollbackByBackups(dir)
		if rep != nil {
			report.Files = rep.Files
			report.HadPendingImport = rep.HadPendingImport
		}
		os.Remove(journalPath)
		return report, rbErr
	}
}

// journalPathsWithin 校验日志中全部路径都位于 dir 内（含暂存目录）。
// 空字符串字段跳过（不构成越界）。
func journalPathsWithin(dir string, journal *importJournal) bool {
	if journal.StageDir != "" && !pathWithin(dir, journal.StageDir) {
		return false
	}
	for _, jf := range journal.Files {
		if jf.TargetPath != "" && !pathWithin(dir, jf.TargetPath) {
			return false
		}
		if jf.StagedPath != "" && !pathWithin(dir, jf.StagedPath) {
			return false
		}
		if jf.BackupPath != "" && !pathWithin(dir, jf.BackupPath) {
			return false
		}
	}
	return true
}

// pathWithin 报告 path 是否位于 dir 内（词法归一化，不解析符号链接）。
func pathWithin(dir, path string) bool {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absDir, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// rollbackByJournal 按日志回滚已替换文件。
func rollbackByJournal(journal *importJournal) error {
	for _, jf := range journal.Files {
		if jf.Skip {
			continue
		}
		var err error
		if jf.HadOriginal {
			err = copyFile(jf.BackupPath, jf.TargetPath)
		} else {
			err = os.Remove(jf.TargetPath)
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		}
		if err != nil {
			return err // 保留日志与备份，可重新恢复
		}
		if jf.BackupPath != "" {
			os.Remove(jf.BackupPath)
		}
	}
	return nil
}

// rollbackByBackups 在日志缺失/损坏时按备份文件恢复。
func rollbackByBackups(dir string) (*RecoveryReport, error) {
	report := &RecoveryReport{}
	for _, name := range planTargetFiles {
		backup := filepath.Join(dir, name+backupSuffix)
		if _, err := os.Stat(backup); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := copyFile(backup, filepath.Join(dir, name)); err != nil {
			return nil, core.NewError(core.ErrStorage, "workspace.recover",
				"无法按备份恢复: "+name, err)
		}
		os.Remove(backup)
		report.Files = append(report.Files, RecoveryFile{Name: name, Action: "restored-old"})
	}
	removeStaleStageDirs(dir)
	report.HadPendingImport = len(report.Files) > 0
	if report.HadPendingImport {
		report.RolledBack = true
	}
	return report, nil
}

// removeStaleStageDirs 删除孤儿暂存目录（无日志引用的残留）。
func removeStaleStageDirs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && len(e.Name()) > len(stagePrefix) && e.Name()[:len(stagePrefix)] == stagePrefix {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}
