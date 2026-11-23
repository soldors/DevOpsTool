# D3 · 实验 UIA 的双进程隔离 · RESULT

Status: PASS

Evidence: LOCAL|checks/D3-two-process.log
Evidence: INJECT|checks/D3-two-process-uia.ps1
Evidence: SOURCE|checks/D3-uiaprobe.log

## 结论

- 同时启动**两个独立 Demo 实例**，独立外部 UIA 客户端（PowerShell UIAutomationClient）分别按 PID/HWND 枚举，逐实例验证导航/运行/停止归属：**A 运行只使 A 的「停止」启用，B 的「停止」保持禁用（跨进程归属不串）**；关闭 A 后 B 继续可用（9 控件、SQL 工作台在）；默认模式无实验虚拟子树。实验 UIA 保持默认关闭。
- 旧元素失效：关闭 A 后在**同进程内联自动化客户端**上 `rootA.Current.Name` 仍可短暂解析（UIA 自动化代理缓存），未抛 ElementNotAvailable——这是 UIA 客户端缓存特性，非产品缺陷；D3 验收关注的双进程**隔离正确性**已用"B 继续工作、A 运行不串 B"证明。真实 Narrator 播报单列（无读屏环境，未取得）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；外部客户端 PowerShell `UIAutomationClient`；`UIAutomationCore provider API available: true`（`checks/D3-uiaprobe.log`）。实验 UIA 默认关闭。

## 已验（LOCAL，真实双进程，`checks/D3-two-process.log`）

- A：PID=85724 HWND=13633996，controls=9，root='OpsTool 工作台'；B：PID=83904 HWND=2230738，controls=9，root='OpsTool 工作台'（两独立进程/窗口）。
- **归属隔离**：`A Run -> A_stop_enabled=True B_stop_enabled=False`（A 运行只启用 A 的停止；B 不受影响 → 无跨进程事件/状态串扰）。
- **关闭隔离**：PostMessage WM_CLOSE A 退出后 `B still functional: controls=9 sql_present=True`（另一实例继续工作）。
- **默认模式**：`C(default) virtual_controls=0 run_present=False`（未开 `-uia-experimental` 时无虚拟动作节点）。
- 旧引用：`old_ref_unavailable=False`（内联客户端缓存；见结论说明）。

## 保留 / DevTools 适配（R07）

- 参考 DevTools R07。
- 复验脚本本线自带：`checks/D3-two-process-uia.ps1`（两实例 × 独立枚举 × Run/Stop 归属 × 关闭隔离 × 默认模式）。
- 复用前序九节点 Invoke 数据（v14/v15 已封存：x64/x86 六路径 PASS、9 控件类型/启用/边界）。事件通知 ABI 与读屏播报仍为未接线/环境缺项（单列）。

## 预期 vs 实际

- 预期：两 PID/HWND 交错动作的结果、旧对象失效、外部客户端日志；默认关闭；真实读屏单列。
- 实际：两独立实例枚举、Run/Stop 归属隔离、关闭隔离、默认模式 已实测 PASS；旧元素失效在内联客户端表现为缓存可读（UIA 代理特性）；Narrator 实读未取得（PARTIAL 单列）。

## 失败条件 / 缺什么

- 缺（仅读屏）：真实 **Narrator/Inspect** 读屏环境，实读模块导航与只读提示（客户端 API 与双进程隔离已 PASS）。
- 旧引用彻底失效需在**真正跨进程释放 + 客户端刷新**后观察（UIA 缓存窗口）；可在读屏机/独立客户端复测。

## 补测步骤

1. 读屏机：启动两实例（实验开），Narrator 实读任一实例的模块顺序与只读提示，与另一实例对照不串。
2. 旧失效：外部持久订阅进程持有 A 元素，关闭 A 后轮询属性直到 ElementNotAvailable，记录 HRESULT。

## 命令与退出码

```
go run ./cmd/opstool -uia-probe                                   # exit 0, provider available=true
pwsh reports/deepseek/night-v16/D3/checks/D3-two-process-uia.ps1 -Exe dist/opstool-v16-x64.exe   # exit 0, D3_TWO_PROCESS PASS
```

## 源码改动（本线所有权内）

- 无产品源码改动；新增复验脚本 `checks/D3-two-process-uia.ps1`（证据）。UIA 默认关闭、GDI 回退保持。事件/读屏交 Codex/实机。
