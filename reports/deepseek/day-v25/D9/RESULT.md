# D9 · Narrator 状态播报 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D9-annotations.log
Evidence: INJECT|checks/d9-annot.ps1

## 结论

- **程序化 UIA 注解（播报可理解性的数据基础）实测**（x64 外部客户端 `FindAll`）：`NODE_COUNT=10` root='OpsTool 工作台'——6 个 TabItem（SQL 工作台/API 调试/SSH 终端/SQL 追踪/审计记录/资产，均 enabled+focusable）、Button「执行查询」(enabled)、Button「停止」(enabled=False, focusable=False)、Text「只读连接」。名称/控件类型/启用/可聚焦齐备，供 Narrator 播报。
- **真实 Narrator 读屏播报（导航、执行/停止、取消、焦点变化的实际播报）需授权独占桌面 + Narrator**；本会话桌面共用、无读屏器前台 → 真实播报 **PARTIAL**。程序化注解与真实读屏分列。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；外部客户端 PowerShell UIAutomationClient `FindAll`；实验 UIA `-uia-experimental`；桌面共用、无读屏前台。

## 已验（LOCAL 程序化，`checks/D9-annotations.log`）

- 10 节点：6 TabItem + Button 执行查询(enabled) + Button 停止(disabled) + Text 只读连接；均带 Name/ControlType/IsEnabled/IsKeyboardFocusable。

## 分层

- 程序化 UIA 属性/可读名：PASS（数据基础）。
- 真实 Narrator 播报：缺（需独占前台 + Narrator）。

## 缺什么 / 补测

- 授权桌面 Narrator：Tab 导航依次聚焦 6 模块 + 执行/停止，记录导航/名称/状态/焦点播报顺序与可理解性；对照本项程序化注解。x64/x86 各记录。

## 参考（DevTools R07 无障碍）

- 参考 R07 焦点/可读名；采纳：语义化 name/controlType/enabled/focusable 供读屏。实际采用点：UIA provider（既有）+ 本项枚举。

## 命令与退出码

```
pwsh checks/d9-annot.ps1 -Exe dist/d9-x64.exe   # exit 0，NODE_COUNT=10，名称/类型/启用/焦点全读
```

## 源码改动（本线所有权）

- 无产品源码改动。证据 `checks/d9-annot.ps1`、`checks/D9-annotations.log`。
