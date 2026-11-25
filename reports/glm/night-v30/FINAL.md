# night-v30 · GLM · FINAL（联审补证版）

## 总账（60 项：60 READY = 60 PASS + 0 BLOCKED）

机检：G1–G60 全部 READY（所有 Status: PASS）。

## 起止 SHA
- 派发基线: `night-v30-follow-up-base` = `e6ab5bb`
- 产品基线: `f210da4`
- 最终 HEAD: `9dbf390` → 联审补证后当前 HEAD

## 修复
基线已含 day-v25 的两项修复（copyWithProgress EOF/短写 + 审计超限行）。night-v30 无新增产品改动。

## 共享问题（Codex）
- interaction_windows.go Enter 白名单已含 sftp-toggle（97cc80c 已入基线）
- fxtest 逐字节中断钩子扩展建议沿用

## 待实机
Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实 IME、读屏器、Alt+F4 实键

## 命令与退出码
- go test ./... -count=1 → 15 包 ok 0 失败
- go vet ./... → 0
- x64/x86 构建 → 通过
