package workspace

// G85 · 未完成导入的恢复：下一次正常打开前调用，保证只看到
// 完整旧配置或完整新配置。
//
// 日志状态语义：
//   - staged（含日志缺失但暂存/备份残留）：回滚——备份还原目标、
//     删除暂存目录与日志 → 完整旧配置；
//   - committed：前滚——删除备份、暂存目录与日志 → 完整新配置。

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"opstool/internal/core"
)

// RecoveryReport 描述一次恢复的观察与动作。
type RecoveryReport struct {
	HadPendingImport bool             `json:"hadPendingImport"`
	RolledForward    bool             `json:"rolledForward,omitempty"`
	RolledBack       bool             `json:"rolledBack,omitempty"`
	Files            []RecoveryFile   `json:"files,omitempty"`
	Notes            []string         `json:"notes,omitempty"`
}

// RecoveryFile 描述单个文件的恢复动作。
type RecoveryFile struct {
	Name   string `json:"name"`
	Action string `json:"action"` // kept-new / restored-old / removed-partial
}

// RecoverPending 恢复目标工作区中未完成的导入；无待恢复导入时返回
// 空报告（幂等，可安全地在每次打开时调用）。
func RecoverPending(dir string) (*RecoveryReport, error) {
	report := &RecoveryReport{}
	journalPath := filepath.Join(dir, journalName)
	data, err := os.ReadFile(journalPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// 无日志：清理陈旧锁与孤儿暂存目录（幂等整理）。
		os.Remove(filepath.Join(dir, lockName))
		removeStaleStageDirs(dir)
		return report, nil
	case err != nil:
		return nil, core.NewError(core.ErrStorage, "workspace.recover", "无法读取导入日志", err)
	}
	var journal importJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		// 日志损坏：按回滚处理（备份文件恢复旧配置）。
		report.Notes = append(report.Notes, "导入日志损坏，按回滚处理")
		rep, rbErr := rollbackByBackups(dir)
		if rep != nil {
			report.Files = rep.Files
		}
		report.HadPendingImport = rep != nil && rep.HadPendingImport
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
		os.Remove(filepath.Join(dir, lockName))
		report.HadPendingImport = true
		report.RolledForward = true
		return report, nil
	case "staged":
		if err := rollbackByJournal(&journal); err != nil {
			return nil, err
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
		os.Remove(filepath.Join(dir, lockName))
		return report, nil
	default:
		report.Notes = append(report.Notes, "导入日志状态未知，按回滚处理")
		rep, rbErr := rollbackByBackups(dir)
		if rep != nil {
			report.Files = rep.Files
		}
		os.Remove(journalPath)
		return report, rbErr
	}
}

// rollbackByJournal 按日志回滚已替换文件。
func rollbackByJournal(journal *importJournal) error {
	for _, jf := range journal.Files {
		if jf.HadOriginal {
			if err := copyFile(jf.BackupPath, jf.TargetPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return core.NewError(core.ErrStorage, "workspace.recover",
					"无法恢复旧配置: "+jf.Name, err)
			}
			os.Remove(jf.BackupPath)
		} else {
			if err := os.Remove(jf.TargetPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return core.NewError(core.ErrStorage, "workspace.recover",
					"无法移除未完成导入的文件: "+jf.Name, err)
			}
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
	os.Remove(filepath.Join(dir, lockName))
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
