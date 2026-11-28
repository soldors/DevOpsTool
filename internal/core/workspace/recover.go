package workspace

// G88 · 未完成导入的恢复：与 Apply 共用排他保护。
//
// 契约：
//   - RecoverPending 与 Apply 使用同一套原子锁与所有权规则：活跃导入
//     期间调用恢复返回"工作区忙"，日志、锁、暂存与目标文件保持原样；
//   - 进程中断后锁陈旧 → 安全接管并恢复；锁仅由当前持有者释放；
//   - 日志中的路径必须位于当前工作区内（防异常路径）；越界/损坏/
//     缺失/版本不支持/状态未知 → 统一"需人工确认"并保留全部材料；
//   - preparing（准备阶段中断）：保留旧配置，清理已确认材料；
//     ready/staged：摘要核验通过后可重入回滚；committed：前滚。

import (
	"encoding/json"
	"errors"
	"fmt"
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
		// G92：无日志时无法确认事务状态与原始内容——存在遗留恢复材料
		// （备份/暂存目录）一律返回"需人工确认"，目标、备份、暂存与
		// 现存文件全部保持原样；禁止仅凭备份存在就自动恢复。
		if legacyRecoveryMaterialsPresent(dir) {
			return nil, errNeedsManual("日志缺失但存在遗留恢复材料（备份/暂存目录），事务状态无法确认")
		}
		removeStaleStageDirs(dir)
		return report, nil
	case err != nil:
		// G92：日志不可读（如路径被目录占据）→ 事务状态无法确认，
		// 需人工确认并保留全部材料。
		return nil, errNeedsManual("导入日志无法读取，事务状态无法确认")
	}
	var journal importJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		// G92：日志损坏——事务状态无法确认，统一返回"需人工确认"，
		// 日志、备份、暂存与目标全部保持原样。
		return nil, errNeedsManual("导入日志损坏，事务状态无法确认")
	}
	// G92：日志版本不受支持 → 事务状态无法确认，需人工确认并保留。
	if journal.Version != 1 {
		return nil, errNeedsManual(fmt.Sprintf("导入日志版本 %d 不受支持，事务状态无法确认", journal.Version))
	}
	// G88：日志引用的路径必须都在当前工作区内（防异常路径）；越界
	// 说明日志不可信 → 需人工确认，不访问工作区外的任何路径。
	if !journalPathsWithin(dir, &journal) {
		return nil, errNeedsManual("导入日志含工作区外路径，事务状态无法确认")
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
		// G92：状态未知 → 事务状态无法确认，需人工确认并保留全部材料。
		return nil, errNeedsManual(fmt.Sprintf("导入日志状态 %q 无法确认", journal.State))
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

// errNeedsManual 是"需人工确认"的统一错误（G92）：缺少可信恢复证据
// 或事务状态无法确认——目标、备份、暂存与现存日志全部保持原样；
// 运维补齐可信恢复证据（有效日志 + 原始摘要）后重试恢复，走已有的
// 完整核验流程。
func errNeedsManual(detail string) error {
	return core.NewError(core.ErrStorage, "workspace.recover",
		"需人工确认: "+detail+"；已保留目标、备份、暂存与现存日志，补齐可信恢复证据后重试", nil)
}

// legacyRecoveryMaterialsPresent 报告目录中是否存在遗留恢复材料
// （备份文件或暂存目录）。
func legacyRecoveryMaterialsPresent(dir string) bool {
	for _, name := range planTargetFiles {
		if _, err := os.Stat(filepath.Join(dir, name+backupSuffix)); err == nil {
			return true
		}
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), stagePrefix) {
				return true
			}
		}
	}
	return false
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
