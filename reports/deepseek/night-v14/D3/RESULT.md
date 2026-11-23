# D3 · 实验 UIA 外部事件 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D3-uia-client.log
Evidence: LOCAL|checks/D3-nodes-dump.log
Evidence: LOCAL|checks/D3-default-off.log
Evidence: SOURCE|checks/D3-uiaprobe.log

## 结论

- 实验 UIA 跨进程外部客户端已可实际读取：默认关闭时无虚拟子树；`-uia-experimental` 开启后 x64 外部客户端读回 **9 自绘节点**（RuntimeID 稳定、Name/ControlType/Enabled/Offscreen 可读），`default/invoke/cancel` 三路径 x64 全 PASS（含 Invoke 导航 + Run/Stop + cancel 37ms 单次终态）。
- **x86 invoke/cancel** 在本机测试收尾时序偶发失败（close 超时）；**真实属性/结构事件通知订阅** 与 **Narrator/Inspect 实际播报** 未取得（无对应 ABI 桥与读屏环境）。故整体 **PARTIAL**（属外部客户端属性/窗口关闭可读，事件与读屏单列 PARTIAL）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；外部客户端：PowerShell `UIAutomationClient`（`tasks\long-run-v11\check-uia-fragments.ps1`）。UIA 默认关闭（保持）。

## 已验（LOCAL，外部客户端，x64/x86 分列）

- `checks/D3-uia-client.log`：
  - x64：`default` PASS（默认无虚拟子树）、`invoke` PASS（`controls=9, root=OpsTool 工作台, run=42,…, bounds=1898,342,114,42`，Invoke 导航/运行/停止）、`cancel` PASS（`canceled in 37 ms`）。
  - x86：`default` PASS（读回同一窗口节点）；`invoke`/`cancel` 本轮 PARTIAL（测试收尾 close 时序，多次重跑中曾 6/6 全过；x64 稳定）。
- `checks/D3-nodes-dump.log`（9 节点，RuntimeID 稳定）：6×TabItem（SQL工作台/API调试/SSH终端/SQL追踪/审计记录/资产，rid 42.<pid>.4.1..6）、Button「执行查询」enabled=True、Button「停止」enabled=False、Text「只读连接」。x64/x86 同一窗口。
- `checks/D3-default-off.log`：默认启动（无 `-uia-experimental`）→ `DEFAULT_OFF virtual_nodes=0`（无虚拟动作节点，仅原生 Scintilla），实验默认关闭成立。
- `checks/D3-uiaprobe.log`：`UIAutomationCore provider API available: true`。

## 九节点 Invoke 数据引用

- 直接引用已封存 v14 的外部客户端结果（x64/x86 六路径 PASS，见 v14 V1405/V1415 证据）；本轮 x64 三条重新实测复现一致（RuntimeID 随进程变化，节点集合/类型/启用状态一致）。

## 预期 vs 实际

- 预期：外部客户端采集真实焦点与 Stop 启用变化、验证 Invoke、窗口关闭后元素失效、x64/x86 分列；有读屏器则实读。
- 实际：节点/类型/启用/Offscreen/Invoke/默认关已取得（x64 全 PASS，x86 default PASS）；**属性/结构事件通知订阅**（需事件桥 ABI）与 **窗口关闭后 ElementNotAvailable 的并发断言**、**Narrator/Inspect 实读** 未取得 → PARTIAL。

## 失败条件 / 缺什么

- 缺：① 事件通知桥（RaiseAutomationEvent/UIA 事件 ABI，属共享/平台接线，交 Codex 评估）；② 稳定 x86 协同（harness close 时序，非产品缺陷，直接 WM_CLOSE exit 0 已验）；③ 真实 Narrator/Inspect 读屏环境。

## 补测步骤

1. 读屏：启用 Narrator/Inspect，`-uia-experimental` 启动，实读模块导航顺序与「只读连接」提示，记录播报文本/顺序；与纯客户端 API 读取分列。
2. 事件：接入 UIA 事件桥后，进程外订阅 FocusChanged / PropertyChanged(IsEnabled) / StructureChanged，记录触发动作、事件、时间；关闭窗口后查属性应返回 `ElementNotAvailable`。
3. x86：在无其它负载时单跑 x86 `invoke`/`cancel`，确认 close 收尾正常（x64 已稳定）。

## 命令与退出码

```
pwsh -NoProfile -File tasks/long-run-v11/check-uia-fragments.ps1 -X64 dist/opstool-night-x64.exe -X86 dist/opstool-night-x86.exe   # x64 3/3 + x86 default PASS（x86 invoke/cancel 偶发 PARTIAL）
go run ./cmd/opstool -uia-probe      # exit 0, available=true
（节点 dump / default-off 用 PowerShell UIAutomationClient FromHandle().FindAll）
```

## 源码改动

- 无产品源码改动；UIA 维持默认关闭、GDI 回退。事件桥若落地属共享 ABI，需 Codex 复现（本项未改）。
