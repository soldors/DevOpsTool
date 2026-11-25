# D20 · UIA 外部客户端坐标 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D20-external.log
Evidence: INJECT|checks/d20-probe.ps1

## 结论

- **外部 UIA 客户端（LOCAL）实证**：以外部 MTA 客户端（UIAutomationClient）识别本应用 PID、`root` 窗口名「OpsTool 工作台」类型 Window；枚举 `NODE_COUNT=10` 白名单节点并读取**屏幕 Bounds**（6 TabItem、Button 执行查询/停止、Text 只读连接），名称/类型/坐标齐备，PID 稳定可辨（`D20-external.log`）。
- **屏幕 Bounds 随移动/最小化变化、ElementProviderFromPoint 屏幕命中**：本会话 `-WindowStyle Hidden` 外部探测，隐藏窗屏幕坐标与实际摆放不一致（同 D17 类），真实移动/最小化 Bounds 跟踪需**可见前台窗口** → **PARTIAL**。ElementProviderFromPoint 命中逻辑见 D17/既有 `uiaPoint` 单测（INJECT）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；实验 UIA 开；外部 UIAutomationClient；桌面共用。

## 已验

- LOCAL `checks/D20-external.log`：PID + 10 节点名称/类型/屏幕 Bounds。
- INJECT `checks/D20-probe.ps1`：外部探测脚本。

## 缺什么 / 补测（PARTIAL）

- 可见前台：外部读 Bounds → 移动窗口 → 复核平移量 = 位移；最小化后 Bounds 收敛；FromPoint 用真实屏幕点命中。

## 参考（R07 无障碍/坐标）

- 参考 R07 UIA 坐标/命中；采纳：外部客户端 PID/Bounds、白名单节点。

## 命令与退出码

```
go build -o dist/n30.exe ./cmd/opstool
pwsh checks/d20-probe.ps1 -Exe dist/n30.exe   # NODE_COUNT=10，PID/Bounds 读出，exit 0
```

## 源码改动（本线所有权）

- 无产品源码改动。证据 `checks/d20-probe.ps1`、`checks/D20-external.log`。
