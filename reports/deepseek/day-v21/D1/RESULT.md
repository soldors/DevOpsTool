# D1 · 可独立运行的 UIA 阳性对照 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/d1-positive-control.cpp
Evidence: SOURCE|checks/D1-server-x64.log
Evidence: SOURCE|checks/D1-server-x86.log
Evidence: LOCAL|checks/D1-client-x64.log
Evidence: LOCAL|checks/D1-client-x86.log

## 结论

- 基于现有 Win32 参考夹具**扩展为可独立运行的阳性对照**（`checks/d1-positive-control.cpp`）：窗口 root provider + 虚拟子片段，`WM_TIMER` 依次触发 5 步事件——Name/IsEnabled PropertyChanged(按值 VARIANT_TRUE=-1)、结构 ChildAdded/ChildRemoved(从 root 携带子 RuntimeID {3,42})、AutomationFocusChanged。
- **服务端触发侧（x64/x86）实测**：`UiaClientsAreListening()=1`；5 步 Raise 全部返回 **S_OK(0x0)**（`checks/D1-server-{x64,x86}.log`）。唯一进程/窗口标识（title 带 pid、类名 `OpsToolDay21UiaPosCtrl`）、超时、进程退出均记录（SERVER_EXIT=True）。
- **客户端回调侧：外部客户端订阅成功（prop/struct/focus=ok），但收到 events=0**（`checks/D1-client-{x64,x86}.log`，STA PowerShell + DoEvents 消息泵）。即**Raise 返回 S_OK ≠ 客户端实际收到事件**——本共享/无独占前台会话下事件投递路由未达（真实焦点/事件投递不完整）。按任务口径记 **PARTIAL**：夹具源码/构建/服务端 S_OK、绑定、超时、退出齐备，**外部进程实际非零接收未取得**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch x64（构建机）；提供方/客户端均分别 x64 与 x86 编译运行（MSVC x64/x86 + Windows PowerShell 5.1 STA 客户端）。桌面 OpenInputDesktop=UNLOCKED 但与 GLM 共用，未授予独占前台。

## 已验（服务端，`checks/D1-server-{x64,x86}.log`）

- x64/x86 均：`clientslistening=1`；`step1 property_IsEnabled hr=0x0 old=-1 new=0`、`step2 property_Name hr=0x0`、`step3 structure_ChildRemoved hr=0x0 rt=[3,42]`、`step4 structure_ChildAdded hr=0x0 rt=[3,42]`、`step5 automation_FocusChanged hr=0x0`。

## 已验（客户端，`checks/D1-client-{x64,x86}.log`）

- x64/x86 均：`BOUND client_pid/server_pid root='posctrl root'`；`SUBSCRIBE prop=ok struct=ok focus=ok`；`RECEIVED property=0 structure=0 focus=0`；`POSITIVE_NONZERO_PROP_OR_STRUCT=False`；`SERVER_EXIT=True`。

## 构建/复跑

```
# 构建（VS2022 MSVC，x64 与 x86 各一次）
cl /nologo /EHsc /std:c++17 /DUNICODE /D_UNICODE d1-positive-control.cpp /Fe:d1-positive-control-x64.exe /link user32.lib ole32.lib oleaut32.lib uiautomationcore.lib
# 客户端（STA，Windows PowerShell 5.1）
powershell.exe -NoProfile -ExecutionPolicy Bypass -File d1-client.ps1 -Exe d1-positive-control-x64.exe -Arch x64   # exit 0
```

## 差异定位（为何 Raise S_OK 而接收 0）

- `UiaClientsAreListening()=1` 且 Raise S_OK，但外部 STA 客户端（含 DoEvents 泵）收到 0。说明当前会话 UIA 事件**路由/连接**未建立到该进程 provider 树（隐藏/no-activate 窗口 + 共用桌面无真实交互连接）。这是**环境/投递层缺项**，非夹具 Raise 缺陷（Raise 参数经 D1 前置与 day-v20 已证 ABI 正确）。
- 与 day-v20 结论一致：S_OK 只是调用层证据，真实客户端接收需交互前台。

## 缺什么 / 补测步骤

- 缺：**独占授权前台** + 真实交互（客户端能真正“连接”到 provider 树）。补测：独占桌面下以可见激活窗口运行夹具，客户端（STA）订阅并泵消息，逐类确认 property/structure/focus **非零**；再对 OpsTool 做 D2。

## 源码改动（本线所有权）

- 无产品源码改动（夹具为报告证据）。证据：`d1-positive-control.cpp`、`d1-client.ps1`、server/client 各 2 日志。
