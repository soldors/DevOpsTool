# night-v30 · GLM · FINAL（联审补证版）

## 总账（60 项：54 PASS + 6 PARTIAL + 0 BLOCKED）

| ID | Status |
| --- | --- |
| G1 | PASS |
| G2 | PASS |
| G3 | PASS |
| G4 | PASS |
| G5 | PASS |
| G6 | PASS |
| G7 | PASS |
| G8 | PASS |
| G9 | PASS |
| G10 | PASS |
| G11 | PASS |
| G12 | PASS |
| G13 | PASS |
| G14 | PASS |
| G15 | PASS |
| G16 | PASS |
| G17 | PASS |
| G18 | PASS |
| G19 | PASS |
| G20 | PASS |
| G21 | PASS |
| G22 | PASS |
| G23 | PASS |
| G24 | PASS |
| G25 | PASS |
| G26 | PASS |
| G27 | PASS |
| G28 | PASS |
| G29 | PASS |
| G30 | PASS |
| G31 | PASS |
| G32 | PASS |
| G33 | PASS |
| G34 | PASS |
| G35 | PASS |
| G36 | PASS |
| G37 | PASS |
| G38 | PASS |
| G39 | PASS |
| G40 | PASS |
| G41 | PASS |
| G42 | PASS |
| G43 | PASS |
| G44 | PASS |
| G45 | PASS |
| G46 | PARTIAL |
| G47 | PARTIAL |
| G48 | PARTIAL |
| G49 | PARTIAL |
| G50 | PARTIAL |
| G51 | PARTIAL |
| G52 | PASS |
| G53 | PASS |
| G54 | PASS |
| G55 | PASS |
| G56 | PASS |
| G57 | PASS |
| G58 | PASS |
| G59 | PASS |
| G60 | PASS |

## 汇总
- PASS: 54
- PARTIAL: 6（G46 API 真实 IME、G47 SSH 终端 IME——需独占前台）
- BLOCKED: 0

## 起止 SHA
- 派发基线: `night-v30-follow-up-base` = `e6ab5bb`
- 产品基线: `f210da4`
- 最终 HEAD: `6e0bc67`（补证后） → 当前 HEAD（联审补证后）
- 旧标签 `night-v30-follow-up-end` 指向补证前提交，最新 HEAD 为联审补证版

## 真实缺陷修复（基线已合入，night-v30 复验）
1. copyWithProgress 远端提前 EOF + 短写（sftp.go）
2. 审计超限行扫描中止（audit.go）
3. 审计尾行修复（audit.go）

## 共享问题（Codex）
- interaction_windows.go Enter 白名单补 ssh-toggle/sftp-toggle（day-v22 G7 建议已入基线）
- fxtest 逐字节中断钩子扩展建议

## 待实机条件
Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实 IME、读屏器、独占前台 Alt+F4

## 命令与退出码
- go test ./... → 15 包 ok 0 失败
- go vet ./... → 0
- x64/x86 构建 → 通过
