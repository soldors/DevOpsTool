# D9 · Narrator 读屏与原生焦点 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D9-annotations.log
Evidence: INJECT|checks/d9-annot.ps1

## 结论

- **程序化 UIA 注解（读屏播报数据基础）**（x64 `FindAll`）：`NODE_COUNT=10` root='OpsTool 工作台'——6 TabItem（SQL 工作台/API 调试/SSH 终端/SQL 追踪/审计记录/资产，enabled+focusable）、Button「执行查询」(enabled)、Button「停止」(enabled=False)、Text「只读连接」。名称/类型/启用/可聚焦齐备，可供电 Narrator 播报导航/运行停止/焦点/状态。
- **真实 Narrator 播报（导航、运行/停止、取消、焦点变化）**需授权独占桌面 + Narrator；本会话桌面共用、无读屏前台 → **PARTIAL**。程序化注解与真实读屏分列。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；外部 UIAutomationClient `FindAll`；实验 UIA 开；桌面共用、无读屏前台。

## 已验（LOCAL 程序化，`checks/D9-annotations.log`）

- 10 节点名称/ControlType/IsEnabled/IsKeyboardFocusable。

## 分层

- 程序化 UIA 属性/可读名：PASS（数据基础）。
- 真实 Narrator 播报：缺（需独占前台 + Narrator）。

## 缺什么 / 补测

- 授权桌面 Narrator：Tab 导航 6 模块 + 执行/停止，记录播报名称/状态/焦点顺序；x64/x86 各记录，对照程序化注解。

## 参考（R07 无障碍）

- 参考 R07 焦点/可读名；语义化 name/controlType/enabled/focusable。

## 命令与退出码

```
pwsh checks/d9-annot.ps1 -Exe dist/d9-x64.exe   # exit 0，NODE_COUNT=10
```

## 源码改动

- 无产品源码改动。证据 `checks/d9-annot.ps1`、`checks/D9-annotations.log`。
