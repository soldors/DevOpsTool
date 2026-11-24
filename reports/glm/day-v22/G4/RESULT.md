# G4 · 审计写入中断和尾行续写 · RESULT

Status: PASS

Evidence: LOCAL|checks/G4-run.log

## 真实缺陷修复（audit.go，本线所有权内）

**尾行修复缺失**：ensureOpen 以 O_WRONLY 打开，崩溃残留的半行（无换行收尾）会与下一条追加合并成损坏行（新记录丢失）。修复：改 O_RDWR 并在打开时检查文件尾字节——非换行则补 `\n`（残留半行保留为损坏行前缀，ReadAll 计损坏行，既有契约不变）；旧文件字节保护（半行前缀逐字节保留）。

## 复现与验证（本轮测试子进程 pid=188992）

- 子进程写 2 条完整终态（sftp-download/succeeded + http-request/failed）+ 半行 + 硬退。
- 重开（修复生效）→ 旧记录 2 条逐字段一致 + 损坏 1 条。
- 续写 g4-audit-4 → 3 行 + 损坏 1；二次读回一致；ID 唯一；最终 sha256 记录于日志。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV22G4AuditSubprocessHalfLine' -v` → exit 0；`go test ./internal/core/audit/` → ok（既有轮转/去重契约回归通过）。
