# D1 · 修复 UIA 外部事件探针 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D1-probe-x64.log
Evidence: LOCAL|checks/D1-probe-x86.log
Evidence: LOCAL|checks/D1-posctrl.log
Evidence: INJECT|checks/D1-event-probe.ps1

## 结论

- **修复了 day-v18 D9 探针的订阅 API 缺陷**：原属性订阅因参数个数错误（3 参）失败；本项改为正确重载 `AddAutomationPropertyChangedEventHandler(element, TreeScope, handler, PropertyId)`，并集中处理焦点/属性/结构三类订阅。**修复后 x64 与 x86 三类订阅均成功**（`focusSub=ok propSub=ok structSub=ok`）。
- **阳性对照在本会话不可得**：headless/shared 桌面下启动的窗口不能真实取得键盘焦点迁移（默认 app 的 native Scintilla 子控件在无真实前台焦点时不触发标准 UIA 焦点事件；notepad 在 Win11 为 UWP、PID 直连窗口不可得）。故 `POSITIVE_CONTROL_EVENTS=False`（未能证明订阅-回调链路实际收到事件）。
- 因此对隔离 OpsTool 实例触发模块切换后 **`SUBJECT_EVENT_COUNTS focus=0 property=0 structure=0`** —— 与 day-v18 联审一致：**零计数不能证明事件均未发出**（缺有效阳性对照）。D1 依任务规则「某类事件无有效对照则记 PARTIAL」→ **PARTIAL**。探针本身已修好（两架构订阅成功），补测需交互终端真实焦点。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；外部客户端 PowerShell `UIAutomationClient`；桌面 OpenInputDesktop=UNLOCKED/session1，但**无真实交互前台焦点迁移**（launched 窗口不取得键盘焦点）；实验 UIA 默认关、按需 `-uia-experimental` 开启。

## 已验

- LOCAL `checks/D1-probe-x64.log` / `D1-probe-x86.log`：`focusSub=ok propSub=ok structSub=ok`（订阅修复成立，两架构）；`SUBJECT_EVENT_COUNTS focus=0 property=0 structure=0`、`SUBJECT_EVENTS_FIRED=False`；`D1_PROBE_DONE`。
- LOCAL `checks/D1-posctrl.log`：尝试默认 app native 子控件作阳性对照 → `POSITIVE_CONTROL_EVENTS=False`（本会话无真实焦点迁移）。
- INJECT `checks/D1-event-probe.ps1`：修正后的探针脚本（正确属性订阅重载 + 焦点/属性/结构订阅 + 阳性对照分支）。

## 保留 / 引用 day-v18 联审 + 本轮新增

- day-v18 联审明确「D9 属性订阅因参数个数失败、Invoke 导航未构造真实焦点迁移、零计数不能证明未发出」。**本轮新增**：修正订阅重载→两架构订阅成功；确认阳性对照在本 headless 会话不可得（缺真实焦点迁移），零计数仍不结论。

## 预期 vs 实际

- 预期：验证订阅+回调有效（阳性对照窗口产生通知）→ 再对 OpsTool 触发焦点/状态/子树切换。
- 实际：订阅 API 修复、两架构订阅成功；**阳性对照缺有效事件（会话无真实焦点迁移）**；OpsTool 触发后 0 计数（不结论，待交互终端阳性对照）。
## 失败条件 / 缺什么 / 补测步骤（最短）

- 缺：**能真实取得键盘焦点的交互终端**（独占测试桌面），使任一标准控件实际获焦 → 触发标准 UIA FocusChanged 作阳性对照。补测：
  1. 独占测试桌面启动 `dist/opstool-day19-x64.exe -uia-experimental` 与一个标准控件窗口（如带 Win32 EDIT 的测试 app）。
  2. 先对标准控件 `SetFocus()`/Alt+Tab，`checks/D1-event-probe.ps1` 阳性对照应 `POSITIVE_CONTROL_EVENTS=True`（证明订阅链路有效）。
  3. 再对 OpsTool 触发焦点/运行状态/子树切换，按类型记录事件数量与对象身份；缺事件即证明 provider 未 Raise（转 D2 接线）。

## 命令与退出码

```
go build -o dist/opstool-day19-x64.exe ./cmd/opstool            # 0
pwsh checks/D1-event-probe.ps1 -Exe dist/opstool-day19-x64.exe  # 0：subs=ok，subject 0 events，positive control unavailable
pwsh checks/D1-event-probe.ps1 -Exe dist/opstool-day19-x86.exe  # 0：同上（x86）
```

## 源码改动（本线所有权内）

- 无产品源码改动。证据脚本 `checks/D1-event-probe.ps1`、`checks/D1-posctrl.ps1` + 三份日志。


