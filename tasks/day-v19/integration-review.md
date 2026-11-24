# day-v19 联审 · 2026-11-24

基线 `18561fe`。DeepSeek `794704d` 与 GLM `2807916` 各 10 项通过结构检查。按逐项 RESULT.md 统计，DeepSeek 为 4 PASS、6 PARTIAL，GLM 为 6 PASS、4 PARTIAL，总计 10 PASS、10 PARTIAL。GLM FINAL 开头汇总误把 G7 计入 PASS。收件 READY 对应证据结构和提交归属，实际运行范围以逐项记录为准。

## SFTP 原生对话框

G1 原驱动记录中，绑定测试 PID 后成功打开并取消真实对话框，目标文件不存在，临时文件为 0。记录也显示 Enter 可从原操作位置再次打开对话框。两次覆盖路径未出现确认提示，同意场景的目标哈希未匹配，所以拒绝/接受覆盖仍待独占桌面复验。

G5 的活体对照显示对话框存在而原查找器漏检。此前后续 Enter 误触发保存是工作树内数据与驱动动作支持的解释。采用已验证的现行 `saveAnyFileDialog`，推迟打开的建议 diff 留在原分支。合入双目录同名 SFTP 下载、SSH 桥初始化故障恢复及 SSH 凭据失败重试回归。

## UIA 通知审查

D1 的三类订阅已成功注册，阳性对照未收到事件，所以主体零计数无法判定投递。D2 的原始事件实现保留在 DeepSeek 分支等候修正，原因如下。

- 属性 API 的两个 `VARIANT` 参数按值声明。原稿直接传两个地址，缺少 x86 的按值调用。用于布尔属性的真值也应是 `VARIANT_TRUE`，即 -1，而原稿写 1。 [属性通知签名](https://learn.microsoft.com/en-us/windows/win32/api/uiautomationcoreapi/nf-uiautomationcoreapi-uiaraiseautomationpropertychangedevent) · [Windows 结构编组](https://learn.microsoft.com/en-us/dotnet/standard/native-interop/customize-struct-marshalling)
- 结构事件原稿走通用事件入口，并用发布后可能已移除的子节点为源。父子结构变化需要经专用结构通知，并准确指向事件所属 provider。 [结构通知 API](https://learn.microsoft.com/en-us/windows/win32/api/uiautomationcoreapi/nf-uiautomationcoreapi-uiaraisestructurechangedevent)
- 原稿的子 provider 缓存持续持有初始引用。既有 `newUIAObject` 会将对象固定在全局映射里，原稿未在元素淘汰或关窗时释放缓存所持引用。

沿用现有实验 UIA 的枚举和 Invoke。接入通知的验收包括双架构 ABI、生命周期回收、外部客户端阳性对照及逐类投递。前台、探针和系统测试各自分层。

## 合入与复测

合入两线源码中可独立复验的定向回归。GLM 的 API 迟到回投回归改从正常发送、取消入口驱动，并确认服务端上下文实际取消；后续请求完成后再验证旧结果被丢弃。DeepSeek 的导出和历史详情回归核对取消/关闭时文件与焦点恢复。截图、前台驱动、现场枚举与未验证的 UIA 源码保留在原分支。主树收录报告以及必要的可复核文本。

x64/x86 全量 Go 测试、普通及 live 静态检查通过，9 项选入的定向回归通过。day-v18 同产品源码候选的跨进程 UIA 枚举、运行和停止 6 项复验通过。候选继续使用 dist/day-v18。独立 Win7、中文 IME、异 DPI/RDP、原生覆盖和真实挂起传输关窗仍待具备对应环境。
