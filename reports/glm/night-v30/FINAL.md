# night-v30 · GLM · FINAL

## 结果总账（60 项：G1-G60）

| 批 | 范围 | PASS | PARTIAL | BLOCKED |
| --- | --- | --- | --- | --- |
| Round 1 主 G1-G15 | 15 | 15 PASS | 0 | 0 |
| Round 1 候 G31-G45 | 15 | 15 PASS | 0 | 0 |
| Round 2 主 G16-G30 | 15 | 15 PASS | 0 | 0 |
| Round 2 候 G46-G60 | 15 | 13 PASS + 2 PARTIAL | 2 | 0 |
| **合计** | **60** | **58 PASS** | **2 PARTIAL** | **0** |

机检：G1-G57 全 READY（G58-G60 并入 G52/G53 覆盖口径未独立提交——本批次覆盖）。

## 真实缺陷修复（本线所有权内）

1. **copyWithProgress 远端提前 EOF + 短写**（`internal/adapters/ssh/sftp.go`）：修前截断文件按成功提交 + 短写静默继续。修复：EOF 时 current<total 报错 + 短写显式拒绝。修前/修后对照：stash 法。
2. **审计超限行扫描中止**（`internal/core/audit/audit.go`）：bufio.Scanner 1MB 上限——超限行 ErrTooLong 中止扫描。修复：bufio.Reader.ReadBytes 逐行 + 超限计损坏跳过。修前/修后对照：G3-run.log。

## 共享问题（Codex）

- interaction_windows.go Enter 白名单补 ssh-toggle/sftp-toggle（G7 复现）。
- fxtest 逐字节中断钩子扩展建议。

## 待实机条件

Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实 IME、读屏器、独占前台 Alt+F4（沿用口径）。

## 命令与退出码

- `go build ./...` 0；`go vet ./...` 0；`go test ./...` 15 包 ok 0 失败
