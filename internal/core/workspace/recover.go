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

// journalPathsWithin 按事务用途校验日志中的全部路径（G93）：
//   - 暂存目录必须是工作区下 .wspstage- 前缀的子目录（不得是根目录
//     自身或无关目录）；
//   - 目标只能是已有配置文件允许列表中的条目，且路径必须等于由工作
//     区根目录与文件名推导的实际路径；
//   - 备份必须与目标同条目（target+backupSuffix），暂存文件必须与
//     暂存目录同条目；
//   - 条目名重复、路径错配、越界、无法确认归属的路径一律拒绝；
//   - Windows 归一化（分隔符/大小写不敏感）；存在的路径经符号链接
//     与目录联接解析后仍必须落在工作区内。
//
// 空字符串字段跳过对应维度的检查。校验失败时调用方返回"需人工确认"，
// 目标与全部材料保持原样。
func journalPathsWithin(dir string, journal *importJournal) bool {
	if journal.StageDir != "" && !validStageDir(dir, journal.StageDir) {
		return false
	}
	allowed := map[string]bool{}
	for _, name := range planTargetFiles {
		allowed[name] = true
	}
	seen := map[string]bool{}
	for _, jf := range journal.Files {
		if !allowed[jf.Name] {
			return false // 无法确认归属：目标文件名不在允许列表
		}
		if seen[jf.Name] {
			return false // 重复条目
		}
		seen[jf.Name] = true
		derivedTarget := normWorkspacePath(filepath.Join(dir, jf.Name))
		if jf.TargetPath != "" && normWorkspacePath(jf.TargetPath) != derivedTarget {
			return false // 目标路径与推导路径错配
		}
		if jf.BackupPath != "" && normWorkspacePath(jf.BackupPath) != derivedTarget+backupSuffix {
			return false // 备份与目标不是同一配置条目
		}
		if jf.StagedPath != "" && journal.StageDir != "" &&
			normWorkspacePath(jf.StagedPath) != normWorkspacePath(filepath.Join(journal.StageDir, jf.Name)) {
			return false // 暂存文件与暂存目录/条目错配
		}
		// 符号链接与目录联接解析 + 实际类型/归属核验（G94）：存在的
		// 路径必须是可信普通文件且解析后仍在工作区内；无法确认类型、
		// 解析失败或归属不符一律拒绝（缺失文件按事务状态与恢复证据
		// 规则处理，不在此拦截）。
		for _, p := range []string{jf.TargetPath, jf.BackupPath, jf.StagedPath} {
			if p == "" {
				continue
			}
			if !resolvedWithin(dir, p) {
				return false
			}
			if _, statErr := os.Lstat(p); statErr == nil {
				if !existingPathIsTrustedPlainFile(dir, p) {
					return false
				}
			}
		}
	}
	return true
}

// existingPathIsTrustedPlainDir 校验存在的路径是真实普通目录：非符号
// 链接、非目录联接（解析后必须仍等于自身）、位于工作区内。
func existingPathIsTrustedPlainDir(dir, path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false // 无法确认类型
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return false // 普通文件/符号链接
	}
	if !resolvedSelfEqual(path) {
		return false // 目录联接（解析目标 ≠ 自身，即使仍在工作区内）
	}
	return resolvedWithin(dir, path)
}

// existingPathIsTrustedPlainFile 校验存在的路径是可信普通文件：非符号
// 链接/目录、解析后等于自身（目录联接拒绝）、位于工作区内。
func existingPathIsTrustedPlainFile(dir, path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false // 无法确认类型
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return false // 符号链接/目录联接/目录
	}
	if !resolvedSelfEqual(path) {
		return false // 解析目标 ≠ 自身（联接或链接）
	}
	return resolvedWithin(dir, path)
}

// resolvedSelfEqual 报告路径经符号链接/目录联接解析后是否仍等于自身
// （归一化比较）。解析失败视为不等（保守拒绝）。
func resolvedSelfEqual(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	return normWorkspacePath(resolved) == normWorkspacePath(abs)
}

// validStageDir 校验暂存目录（G94）：必须是工作区根目录下、符合本次
// 事务命名规则（.wspstage- 前缀）的直接子目录；路径存在时必须是真实
// 普通目录——普通文件、符号链接与目录联接一律拒绝（即使解析目标
// 仍在工作区内）。
func validStageDir(dir, stageDir string) bool {
	norm := normWorkspacePath(stageDir)
	normRoot := normWorkspacePath(dir)
	if norm == normRoot || !pathWithin(dir, stageDir) {
		return false // 根目录自身或越界
	}
	rel, err := filepath.Rel(normRoot, norm)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") ||
		strings.Contains(rel, string(filepath.Separator)) {
		return false // 不是工作区根目录的直接子目录
	}
	if !strings.HasPrefix(rel, stagePrefix) {
		return false // 非本次导入的暂存子目录
	}
	if _, lerr := os.Lstat(stageDir); lerr == nil {
		// 路径存在：必须是真实普通目录。
		if !existingPathIsTrustedPlainDir(dir, stageDir) {
			return false
		}
	}
	return resolvedWithin(dir, stageDir)
}

// normWorkspacePath 归一化路径用于比较（Windows：分隔符统一 + 大小写
// 不敏感；其他平台仅 Clean）。
func normWorkspacePath(p string) string {
	return strings.ToLower(filepath.Clean(p))
}

// resolvedWithin 报告 path 经符号链接/目录联接解析后是否仍位于 dir 内。
// 路径不存在时解析其已存在的父目录再拼接（幂等，不访问外部）。
func resolvedWithin(dir, path string) bool {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	resolvedDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		resolvedDir = absDir
	}
	resolved, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		// 路径尚不存在：解析父目录后拼接基名。
		parent := filepath.Dir(absPath)
		resolvedParent, perr := filepath.EvalSymlinks(parent)
		if perr != nil {
			resolved = absPath
		} else {
			resolved = filepath.Join(resolvedParent, filepath.Base(absPath))
		}
	}
	rel, err := filepath.Rel(resolvedDir, resolved)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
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
