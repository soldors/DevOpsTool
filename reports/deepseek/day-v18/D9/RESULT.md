# D9 · UIA 外部客户端焦点事件复验 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D9-uia-client.log
Evidence: LOCAL|checks/D9-event-subscribe.log
Evidence: INJECT|checks/D9-event-subscribe.ps1

## 结论

- **跨进程枚举 + Invoke 正常**：day-v18 合并基线上外部 UIA 客户端 x64/x86 × default/invoke/cancel **6/6 PASS**（9 自绘控件、root=OpsTool 工作台、Invoke 模块导航/Run-Stop）。
- **事件通知未真正发出（可复现）**：外部进程订阅 FocusChanged + StructureChanged（Subtree）并对「API 调试」执行 Invoke 后，`EVENT_COUNTS focus=0 property=0 structure=0`、`EVENTS_FIRED=False` —— Go provider 目前**未接线 UIA 事件通知 ABI**（RaiseAutomationEvent/PropertyChanged 等），故焦点/状态事件不触发。实验仍默认关闭。
- 因此真实"焦点/停止状态事件是否真正发出"为**明确未触发**（可复现记录），枚举与 Invoke 已 PASS；事件接线属共享/平台 ABI，交 Codex。整体 **PARTIAL**（枚举 PASS + 事件未触发可复现）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；外部客户端 PowerShell `UIAutomationClient`；实验 UIA 按需开启（默认关）。

## 已验

- LOCAL `checks/D9-uia-client.log`：x64/x86 六路径 `UIA_CLIENT PASS`（含 `controls=9, root=OpsTool 工作台, run=...`）。
- LOCAL `checks/D9-event-subscribe.log`：`PID/HWND` 枚举 OK；订阅 FocusChanged+StructureChanged 后 Invoke 模块切换 → `EVENT_COUNTS focus=0 property=0 structure=0`、`EVENTS_FIRED=False`。`prop-sub 参数计数` 为脚本 PowerShell 重载用法差异（不影响结论：焦点/结构订阅成功但 0 事件）。

## 保留 / 引用前序 + 本轮新增

- 复用 night-v14–v17 的九节点/Invoke 跨进程证据（直接引用，不扩大默认覆盖）。**本轮新增**：在 day-v18 合并基线上实测事件订阅 0 触发，明确记录“事件 ABI 未接线”的可复现事实。

## Codex 接线最短复现（建议）

- 现状：`ui_v11_a11y_*` provider 无 `UiaRaiseAutomationEvent`/`UiaRaiseAutomationPropertyChangedEvent` 调用；provider 的 `GetPropertyValue` 变化不回投事件。
- 最小方案：在状态变化点（如 `setNativeTheme`、run 状态 `onRunEvent`、active module 切换）对相应 provider 调用 `UiaRaiseAutomationPropertyChangedEvent(provider, IsEnabledPropertyId/NamePropertyId, ...)` 与焦点变化处 `UiaRaiseAutomationEvent(focusProvider, UIA_AutomationFocusChangedEventId)`；需 `UIAutomationCore.dll` 对应导出与 provider 指针生命周期管理。复现：运行 `checks/D9-event-subscribe.ps1`，接线前 `EVENTS_FIRED=False`，接线后应 >0。

## 预期 vs 实际

- 预期：外部客户端实际订阅导航及停止状态，检查焦点/状态事件是否真正发出；沿用实验默认关。
- 实际：枚举/Invoke PASS；**事件未触发（EVENTS_FIRED=False，可复现）**；实验默认关。

## 命令与退出码

```
pwsh tasks/long-run-v11/check-uia-fragments.ps1 -X64 dist/opstool-day-x64.exe -X86 dist/opstool-day-x86.exe   # 6/6 UIA_CLIENT PASS
pwsh reports/deepseek/day-v18/D9/checks/D9-event-subscribe.ps1 -Exe dist/opstool-day-x64.exe                    # exit 0，EVENTS_FIRED=False（事件未接线）
```

## 源码改动（本线所有权内）

- 无产品源码改动（事件 ABI 属共享/平台接线，交 Codex，见上）。证据脚本 `checks/D9-event-subscribe.ps1` + 两份日志。
