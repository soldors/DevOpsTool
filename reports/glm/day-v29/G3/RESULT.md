# G3 · 审计超限与 I/O 失败的用户路径 · RESULT

Status: PASS

Evidence: LOCAL|checks/G3-run.log

## 结论（>1MB 超限行 + CreateFileW 独占句柄 I/O 失败）

- **超限行**（1.1MB）计损坏不中止——前后记录均读回（g3-o-1 / g3-o-3）。
- **I/O 写失败**：CreateFileW 独占句柄锁定 → audit.Open 报错（独占锁定下 audit.Open 应失败）→ 原文件字节保护。
- **恢复**：解除独占 → 重开追加安全 → 三行（2 旧 + 1 新）ID 唯一。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV29G3AuditOversizeAndIOFail' -v` → exit 0。
