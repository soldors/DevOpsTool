# D6 · Win10 候选的用户手测包 · RESULT

Status: PASS

Evidence: LOCAL|checks/D6-acceptance-run.log
Evidence: INJECT|checks/candidate-acceptance.ps1
Evidence: SOURCE|checks/Win10-manual-checklist.md

## 结论

- 交付一份**独立 Win10 离线验收包**（本任务 `checks/` 内）：`candidate-acceptance.ps1`（一键采集 OS/build/架构/DPI、候选 PE 架构+SHA256+大小、启动退出码、耗时、`-smoke` 结果并写 JSON）+ `Win10-manual-checklist.md`（目标机手测步骤与结果表）。测试员把同一候选拷到 Win10 目标机按清单运行即可产出 TARGET 证据。
- **当前机验证一轮收件流程（LOCAL）**：`candidate-acceptance.ps1` 对 `opstool-day-x64.exe` 运行 → hostOS=Win11 build26300 / arch=64 / dpi=96 / pe=x86-64 / sha256=`128E663B…FE12445` / exit=0 / smoke=PASS，写出 `acceptance-*.json`。收件流程可用。
- **仅由目标机产生 TARGET**：真实 Win10 目标机上的 TARGET 运行由测试员按清单执行，本会话无独立 Win10，故 TARGET 部分单列待测（不影响本包作为可交付验收包 PASS）。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300，Arch 64，DPI 96；Go go1.26.1。无独立 Win10 目标机。

## 已验（LOCAL + 交付件）

- LOCAL `checks/D6-acceptance-run.log`：`opstool-day-x64.exe` → exit 0 / smoke PASS / sha256=`128E663B52EA795FA77499F8849047CB05FF14A80CD57A7BEAEEE1DCEFE12445`，JSON 已写。
- 交付：`checks/candidate-acceptance.ps1`（工具）、`checks/Win10-manual-checklist.md`（手测清单+结果表）、`checks/acceptance-*.json`（本次记录）。

## 保留 / 引用前序 + 本轮新增

- 复用 night-v14 D6 / v17 候选采集思路。**本轮新增**：整理成可交接的 Win10 专用离线验收包（含清单与结果表）并在 day-v18 合并基线上跑通一轮收件（LOCAL）。

## 预期 vs 实际

- 预期：复用现有候选验收工具生成独立 Win10 离线包验收入口（运行/切页/关闭/重启/证据清单）；当前机验证一轮收件，交目标机复跑；只由目标机产生 TARGET。
- 实际：包与一键入口已交付，当前机收件一轮 PASS（LOCAL）；**Win10 目标机 TARGET 待测试员执行**（单列）。

## 失败条件 / 缺什么 / 补测步骤

- 缺：**独立 Win10 目标机**（TARGET 证据来源）。补测（交测试员）：按 `Win10-manual-checklist.md`：拷候选→`certutil SHA256` 核对→`candidate-acceptance.ps1`→手工 UI 走查（首帧/切模块/查询/切页/主题/关闭重开）→填结果表，标 TARGET。

## 命令与退出码

```
pwsh -NoProfile -File reports/deepseek/day-v18/D6/checks/candidate-acceptance.ps1 -Exe dist/opstool-day-x64.exe -OutDir <dir>   # exit 0，PASS（LOCAL）
```

## 源码改动（本线所有权内）

- 无产品源码改动。交付：`checks/candidate-acceptance.ps1`、`checks/Win10-manual-checklist.md`、`checks/acceptance-*.json`。
