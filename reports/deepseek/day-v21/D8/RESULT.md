# D8 · 真实读屏和前台焦点 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D8-annotations.log
Evidence: INJECT|checks/d8-annotations.ps1

## 结论

- **程序化 UIA 注解（读屏可理解性的数据基础）实测**（x64 外部客户端 `FindAll`）：`NODE_COUNT=10` root='OpsTool 工作台'——6 个 TabItem（SQL 工作台/API 调试/SSH 终端/SQL 追踪/审计记录/资产，均 enabled+focusable）、Button「执行查询」(enabled)、Button「停止」(enabled=False, focusable=False)、Text「只读连接」。名称/控件类型/启用/可聚焦齐备，供读屏播报（`checks/D8-annotations.log`）。
- **真实 Narrator / 读屏器前台播报（鼠标/键盘导航、执行/停止名称与状态、焦点播报）需授权独占桌面环境**；本会话无读屏器前台 → **PARTIAL**。程序化 FindAll 与真实读屏单列。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；外部客户端 PowerShell UIAutomationClient `FindAll`；实验 UIA `-uia-experimental`；桌面共用、无读屏器前台。

## 已验（LOCAL 程序化注解，`checks/D8-annotations.log`）

- 10 节点：6 TabItem + Button 执行查询(enabled) + Button 停止(disabled) + Text 只读连接；均带 Name/ControlType/IsEnabled/IsKeyboardFocusable。

## 保留 / 引用前序 + 本轮新增

- 承接 day-v20 D4 枚举/订阅。**本轮新增**：程序化注解清单（名称/类型/启用/可聚焦）作为读屏可理解性数据；明确真实读屏缺项。

## 预期 vs 实际 / 缺什么

- 预期：授权桌面 Narrator 或检查器观察鼠标/键盘导航、执行/停止名称与状态、焦点播报；对 D2 接收结果记录读屏可理解性；程序化与真实读屏分列。
- 实际：程序化注解齐备（10 节点名称/状态）；**真实 Narrator 播报未取得** → PARTIAL。
- 缺/补测：**独占授权桌面 + Narrator**：Tab 导航依次聚焦 6 模块与执行/停止，记录播报名称/状态/焦点顺序；对照本项程序化注解。

## 命令与退出码

```
pwsh checks/d8-annotations.ps1 -Exe dist/d8-x64.exe   # exit 0，NODE_COUNT=10，名称/类型/启用/焦点全部读取
```

## 源码改动（本线所有权）

- 无产品源码改动。证据：`checks/d8-annotations.ps1`、`checks/D8-annotations.log`。
