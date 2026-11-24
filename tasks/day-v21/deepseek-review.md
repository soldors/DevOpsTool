# day-v21 DeepSeek 单线联审

派发点 `92e2415`，来源 `day-v21-deepseek` @ `a4e93f7`。D1–D10 收件检查均为 READY。原台账 3 PASS、7 PARTIAL。本次收录可独立复跑的 D3、D10 回归，只涉及测试代码。上一轮和本轮 GLM、Core 工作树均独立保留。

## 证据裁决

- **D1/D2 UIA 投递仍为 PARTIAL。** 两架构订阅及调用日志可复核，客户端接收计数为 0。D1 夹具新增事件从根 provider 上报并传入子 RuntimeID，SDK 规定应由新增的子 provider 上报，仅移除事件携带该 RuntimeID。夹具还没有同步更新 Name、IsEnabled 和结构状态，且按启动后固定计时触发。D2 的独立枚举日志在 x64/default 关闭环节失败，x86 完整矩阵没有完成。新版夹具需要原生 MTA 事件处理器、订阅后握手、确实变化的树和真实客户端回调。共享桌面对焦点的影响保留为单独变量。 [结构事件语义](https://learn.microsoft.com/en-us/windows/desktop/api/uiautomationcore/ne-uiautomationcore-structurechangetype) · [结构通知 API](https://learn.microsoft.com/en-us/windows/desktop/api/UIAutomationCoreApi/nf-uiautomationcoreapi-uiaraisestructurechangedevent) · [客户端线程要求](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-threading)
- **D3 引用回收。** 将 churn 测试改为通过实际 `uiaWindow.publish` 触发节点移除，逐轮断言峰值与准确基线。原关窗测试在 Raise 返回后执行清理，且调用预期是无监听 no-op。监听回调期间关闭仍待独立验证。原句柄测试只打开了系统空设备，联审以真实 paintprobe 的归档日志为绘制侧证据。
- **D9 原型截图。** 96 与 120 样本可用于参考。144 样本包含无关前台窗口且底部被裁切，已从验收和整合材料中排除。实际字体族与三档同尺寸可比样本仍待独立采集。
- **D10 SQL 工作区。** 保留循环测试，并改为硬性断言失败终态、历史详情入口/焦点、绘制器主题与会话移除。测试运行在无 HWND 的模型层。真实 Scintilla 子窗口资源回收需要单独样本。
- **D4–D8。** 原生 SQL 另存为、真实 IME、跨 DPI/RDP、Win7 SP1 目标机与 Narrator 保持待验。Win7 x86 构建和当前机冒烟归为 LOCAL。

## 复验

本次 x64/x86 `go build ./...`、`go vet ./...`、`go test -count=1 ./...` 均通过。现场取证保留在原分支。本次前台证据来自对原日志及有效截图的复核。
