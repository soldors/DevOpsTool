# V1201 · 实验 UIA 焦点、读屏与窗口退出 · FINAL（D1461–D1510）

## 摘要

- 起始 `v12-V1201-start`=`964c3d6`（源基线 9adbbdf，v11 已接通 Go UIA 子树+跨进程 Invoke）。结论：50 轮，PASS 40 / PARTIAL 10 / BLOCKED 0。
- 环境：Win11 内核 26300；桌面未锁屏；外部 UIA 客户端（PowerShell `UIAutomationClient`）可用。

## 真实验证（外部 UIA 客户端，跨进程）

`tasks\long-run-v11\check-uia-fragments.ps1` 对当前构建运行 → **6/6 PASS**（x64/x86 × default/invoke/cancel）：读取到 **9 个自绘虚拟节点**（root=OpsTool 工作台），RuntimeID 稳定、Bounds 有效、Invoke 模块导航与 Run/Stop 生效、cancel 30–37ms 单次终态、default 无实验子树（`checks/D1461-uia-client-baseline.log`）。节点真实类型（6×TabItem 模块 / Button 执行查询 / Button 停止禁用 / Text 只读连接）与屏幕边界见 `checks/D1462-nodes-dump.log`。

## 本线实现

- 本包无新增生产源码（v11 已交付 Go UIA 子树/Invoke/汇编 point ABI，v12 复用真实入口）。证据 `reports/deepseek/v12/V1201/`。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` | 0 | 通过 |
| `check-uia-fragments.ps1 -X64 -X86` | 0 | 6/6 UIA_CLIENT PASS |
| 节点 dump（UIAutomationClient FromHandle） | 0 | 9 节点类型/边界 |

## 证据与十组 SHA

`checks/D1461-uia-client-baseline.log`、`D1462-nodes-dump.log`、`D1461-D1465.md`…`D1506-D1510.md`。
十组 SHA：`32163e2 3cd6da0 1b6da9a ab0fa1a 212616e 2788e25 37ca965 0882ff9 61e9b7f d7de535`。

## 待验（PARTIAL 10 项）

- **真实 Narrator/Inspect**（D1465/1491/1492/1493/1494/1508）：无读屏/Inspect 环境；客户端 API 实测与真实朗读分列（D1495）。
- **负坐标屏**（D1484）：无第二显示器。
- **次级窗口失效 ElementNotAvailable**（D1474）、**旧订阅跨窗口**（D1488）、**读屏事件缺口**（D1490）：需并发/读屏夹具。

