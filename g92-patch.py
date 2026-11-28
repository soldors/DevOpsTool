# -*- coding: utf-8 -*-
"""G92: unify no-evidence recovery branches to needs-manual confirmation."""
import io

p = r'D:\Codes\DevOpsTool\.cache\glm-workspace-recovery\worktree\internal\core\workspace\recover.go'
src = io.open(p, encoding='utf-8').read()

# 1. ErrNotExist branch: materials present -> needs-manual retain; nothing -> idle clean.
old = """	switch {
	case errors.Is(err, os.ErrNotExist):
		// 无日志：存在遗留备份（日志丢失，如提交标记写入失败后清理）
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
		return report, nil"""
new = """	switch {
	case errors.Is(err, os.ErrNotExist):
		// G92：无日志时无法确认事务状态与原始内容——存在遗留材料
		// （备份/暂存目录）一律返回"需人工确认"，目标、备份、暂存与
		// 现存文件全部保持原样；禁止仅凭备份存在就自动恢复。
		if legacyRecoveryMaterialsPresent(dir) {
			return nil, errNeedsManual("日志缺失但存在遗留恢复材料（备份/暂存目录），事务状态无法确认")
		}
		removeStaleStageDirs(dir)
		return report, nil"""
assert old in src, 'ErrNotExist anchor'
src = src.replace(old, new)

# 2. Corrupted journal: needs-manual retain (no deletion).
old = """	var journal importJournal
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
	}"""
new = """	var journal importJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		// G92：日志损坏——事务状态无法确认，统一返回"需人工确认"，
		// 日志、备份、暂存与目标全部保持原样。
		return nil, errNeedsManual("导入日志损坏，事务状态无法确认")
	}"""
assert old in src, 'corrupt anchor'
src = src.replace(old, new)

# 3. Version check + path failure + unknown state -> needs-manual.
old = """	// G88：日志引用的路径必须都在当前工作区内（防异常路径）；越界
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
	switch journal.State {"""
new = """	// G92：日志版本不受支持 → 事务状态无法确认，需人工确认并保留。
	if journal.Version != 1 {
		return nil, errNeedsManual(fmt.Sprintf("导入日志版本 %d 不受支持，事务状态无法确认", journal.Version))
	}
	// G88：日志引用的路径必须都在当前工作区内（防异常路径）；越界
	// 说明日志不可信 → 需人工确认，不访问工作区外的任何路径。
	if !journalPathsWithin(dir, &journal) {
		return nil, errNeedsManual("导入日志含工作区外路径，事务状态无法确认")
	}
	switch journal.State {"""
assert old in src, 'version/path anchor'
src = src.replace(old, new)

old = """	default:
		report.Notes = append(report.Notes, "导入日志状态未知，按回滚处理")
		rep, rbErr := rollbackByBackups(dir)
		if rep != nil {
			report.Files = rep.Files
			report.HadPendingImport = rep.HadPendingImport
		}
		os.Remove(journalPath)
		return report, rbErr
	}
}"""
new = """	default:
		// G92：状态未知 → 事务状态无法确认，需人工确认并保留全部材料。
		return nil, errNeedsManual(fmt.Sprintf("导入日志状态 %q 无法确认", journal.State))
	}
}"""
assert old in src, 'unknown state anchor'
src = src.replace(old, new)

# 4. Remove rollbackByBackups; add errNeedsManual + legacyRecoveryMaterialsPresent.
old = """// rollbackByBackups 在日志缺失/损坏时按备份文件恢复。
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
}"""
new = """// errNeedsManual 是"需人工确认"的统一错误（G92）：缺少可信恢复证据
// 或事务状态无法确认——目标、备份、暂存与现存日志全部保持原样；
// 运维补齐可信恢复证据（有效日志 + 原始摘要）后重试恢复。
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
}"""
assert old in src, 'rollbackByBackups anchor'
src = src.replace(old, new)

# 5. fmt import.
old = """import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"opstool/internal/core"
)"""
new = """import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"opstool/internal/core"
)"""
assert old in src, 'imports anchor'
src = src.replace(old, new)
io.open(p, 'w', encoding='utf-8', newline='\n').write(src)
print('recover.go patched')
