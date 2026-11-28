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
		// 无日志：存在孤儿备份（日志丢失，如提交标记写入失败后清理）
		// 时按备份回退到完整旧配置；否则仅清理孤儿暂存目录。
		hasBackups := false
		for _, name := range planTargetFiles {
			if _, statErr := os.Stat(filepath.Join(dir, name+backupSuffix)); statErr == nil {
				hasBackups = true
			}
		}
		if hasBackups {
			report.Notes = append(report.Notes, "导入日志缺失但存在备份：按备份回退")
			rep, rbErr := rollbackByBackups(dir)
			if rep != nil {
				report.Files = rep.Files
				report.HadPendingImport = rep.HadPendingImport
				report.RolledBack = rep.RolledBack
			}
			removeStaleStageDirs(dir)
			return report, rbErr
		}
		removeStaleStageDirs(dir)
		return report, nil
	case err != nil:
		return nil, core.NewError(core.ErrStorage, "workspace.recover", "无法读取导入日志", err)
	}
	var journal importJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		// 日志损坏：按本地备份回退处理；恢复成功后才移除损坏日志
		// ——失败时保留全部材料（可重试）。
		report.Notes = append(report.Notes, "导入日志损坏，按回滚处理")
		rep, rbErr := rollbackByBackups(dir)
		if rep != nil {
			report.Files = rep.Files
			report.HadPendingImport = rep.HadPendingImport
		}
		if rbErr == nil {
			os.Remove(journalPath)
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
	case journalStateCommitted:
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
	case journalStatePreparing:
		// G89：准备阶段中断——替换尚未开始（状态机保证），原配置完好；
		// 仅清理本次导入已确认的暂存材料与预备备份。
		for _, jf := range journal.Files {
			if jf.BackupPath != "" {
				os.Remove(jf.BackupPath)
			}
		}
		os.RemoveAll(journal.StageDir)
		os.Remove(journalPath)
		report.Notes = append(report.Notes, "准备阶段中断：原配置完好，已清理未完成的导入材料")
		return report, nil
	case journalStateReady, journalStateStaged:
		// 备份已就绪且可能已开始替换（staged 为旧版本日志，等价处理）：
		// 可重入回滚——全部恢复并校验成功才清理材料。
		if err := rollbackByJournal(&journal); err != nil {
			// 回滚失败：保留日志与备份（冷启动可重试恢复），显式返回；
			// 错误消息保留底层原因（如"需人工确认"）。
			return nil, core.NewError(core.ErrStorage, "workspace.recover",
				"恢复未完成（回滚失败），已保留导入日志与备份，可重新恢复: "+errMessage(err), err)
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

// rollbackByJournal 按日志回滚已替换文件（可重入，G89）：全部目标
// 恢复并校验成功之前不删除日志与备份；备份缺失视为已在先前恢复中
// 还原（跳过）；重复执行幂等。
func rollbackByJournal(journal *importJournal) error {
	return rollbackAllChecked(journal.Files, "")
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
