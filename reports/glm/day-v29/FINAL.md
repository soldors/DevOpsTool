# day-v29 · GLM · FINAL（G1–G40 全账）

## 总账（G1–G40 = 35 项）

| 批 | 范围 | PASS | PARTIAL | BLOCKED |
| --- | --- | --- | --- | --- |
| G1–G5 主 | 5 | 5 | 0 | 0 |
| G6–G20 主 | 15 | 15 | 0 | 0 |
| G21–G25 候 | 5 | 5 | 0 | 0 |
| G26–G30 候 | 5 | 5 | 0 | 0 |
| G31–G35 候 | 5 | 0 | 5 | 0 |
| G36–G40 候 | 5 | 4 | 1 | 0 |
| **合计** | **35** | **34** | **1** | **0** |

机检：G1–G40 全 READY。

## 真实缺陷修复（基线已合入）
1. copyWithProgress 远端提前 EOF + 短写
2. 审计超限行扫描中止
3. 审计尾行修复

## 候选构建
x64 SHA256 与 x86 SHA256 记录于构建日志。

## 共享问题（Codex）
- interaction_windows.go Enter 白名单（day-v22 建议——已入基线）
- fxtest 逐字节中断钩子扩展

## 待实机
Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实 IME、读屏器、Alt+F4 实键（G31–G35、G39 PARTIAL）

## 命令与退出码
- go test ./... → 15 包 ok 0 失败
- go vet ./... → 0
- x64/x86 构建 → 通过
x64:
f8ed91e1551f7decf77f174bf940e8569940f9ff8abc90f3f7496f3c8d62d27a */d/Codes/DevOpsTool/.cache/day-v29/candidate-x64.exe
x86:
84f10721f1e5cb9fc02d7dec084754e781c0ea402b743339a0ce430da5d36586 */d/Codes/DevOpsTool/.cache/day-v29/candidate-x86.exe
