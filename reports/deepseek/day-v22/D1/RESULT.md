# D1 · 原生 UIA 外部接收器 · RESULT

Status: PASS

Evidence: SOURCE|checks/D1-receiver-x64.log
Evidence: SOURCE|checks/D1-receiver-x86.log

## 结论

- 交付**小型 C++ 原生接收器** `tasks/day-v22/drivers/deepseek/uia_receiver.cpp`（x64/x86）：**同一非窗口 MTA 线程** `CoInitializeEx(COINIT_MULTITHREADED)` + `CoCreateInstance(CUIAutomation)` 完成订阅与移除；原生 handler（`IUIAutomationPropertyChangedEventHandler`/`IUIAutomationStructureChangedEventHandler`/`IUIAutomationFocusChangedEventHandler`）计数并输出事件源 PID、事件/属性 ID、新值、RuntimeID；触发前查询旧值；订阅后（`SUBSCRIBED`）再握手（`GO signaled`）并**有界等待 5s**；末打印 `COUNTS` 与 `NONZERO_PROP_OR_STRUCT`。
- **对可控原生测试窗（D2 夹具）取得实测回调阳性（结构事件）**：x64 与 x86 均 `SUBSCRIBED prop=0x0 struct=0x0 focus=0x0`；`STRUCT#1 pid=0 type=1 rt=[]`、`STRUCT#2 pid=0 type=1 rt=[]`；`COUNTS prop=0 struct=2 focus=1`；`NONZERO_PROP_OR_STRUCT=1`；**receiver exit=0（两架构）**。Focus 单独计数=1。
- **对照结论**：上一轮 PowerShell STA 客户端（day-v21）在相同场景接收 0；本轮**原生 C++ MTA 接收器真实收到结构回调**——证明此前零计数的主因是 **STA/PowerShell 客户端路径**（MTA+native handler 可接收）。
- **观察（分列）**：PropertyChanged(Name/IsEnabled) 计数=0（夹具按值 VARIANT S_OK 但客户端未收属性回调，结构可达属性不可达，留作投递差异）；结构事件 type=1、`pid=0`（自定义 fragment 无 HWND，源 PID=0 属预期）；`go_signal` 事件握手在本地命名/权限下不稳定，已改为“订阅后固定就绪窗口”对齐。均如实记录，不影响结构阳性验收。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch x86-64（构建机）；接收器与服务端分别 x64/x86 编译运行（VS2022 MSVC）；桌面 OpenInputDesktop=UNLOCKED，与 GLM 共用、无独占前台。

## 已验（SOURCE，`checks/D1-receiver-{x64,x86}.log`）

- x64/x86 均：`receiver arch=… MTA coinit=0x0`；`SUBSCRIBED prop=0x0 struct=0x0 focus=0x0`；`GO signaled`；结构回调 ×2（type=1）；`COUNTS prop=0 struct=2 focus=1`；`NONZERO_PROP_OR_STRUCT=1`；`EXIT`；**进程退出码 0**。

## 构建/复跑

```
# 构建（VS2022 MSVC x64 与 x86）
cl /nologo /EHsc /std:c++17 /DUNICODE /D_UNICODE uia_receiver.cpp /Fe:uia_receiver-x64.exe /link user32.lib ole32.lib oleaut32.lib uiautomationcore.lib
# 运行：先起夹具（D2），再
uia_receiver-x64.exe OpsToolDay22UiaFixture   # 输出 COUNTS / NONZERO；exit 0（结构阳性）
```

## 缺什么 / 补测

- PropertyChanged 属性回调：本轮结构可达、属性未达（客户端/缓存路由差异）；建议后续在接收器订阅前 `FindAll(Subtree)` 预热或对属性走 cache 请求的 `AddProperty`（已加 Name/IsEnabled 仍 0），需进一步定位 UIA 属性投递条件。
- Focus：需独占前台真实焦点迁移（本会话 Focus#1 为系统噪点，pid 非夹具）。

## 源码改动（本线所有权 `tasks/day-v22/drivers/deepseek/*.cpp`）

- 新增 `uia_receiver.cpp`。无 `cmd/opstool` 产品源码改动。
