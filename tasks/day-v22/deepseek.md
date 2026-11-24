# DeepSeek · day-v22 长任务

工作树 `D:\Codes\DevOpsTool\.cache\day-v22\deepseek-ui`，分支 `day-v22-deepseek`，基线 `day-v22-follow-up-base`。负责原生实验 UIA、SQL 窗口交互、Scintilla 与 GDI。 [派发与收件](README.md) · [day-v21 联审](../day-v21/deepseek-review.md)

| ID | 优先级 | 任务 | 开发与验收 | 交付证据 |
| --- | --- | --- | --- | --- |
| D1 | 主 | 原生 UIA 外部接收器 | 交付小型 C++ 客户端，COM 事件订阅和移除在相同非窗口 MTA 线程执行，回调用原生 handler：计数并写入事件源 PID、事件/属性 ID、新值或 RuntimeID，旧值取触发前查询。加入订阅/触发握手与有界退出。先对可控原生测试窗取得已知变化回调，保留测试窗实际动作与接收对照。 | 客户端源码、双架构构建/运行入口、订阅 ACK、接收日志与失败退出码。至少一个稳定的 Name/IsEnabled 或结构事件阳性。Focus 分开计数，缺授权前台保留对应缺项。 |
| D2 | 主 | 修复 UIA 虚拟子树参考夹具 | 从 day-v21 D1 源码取可复用部分，实际变更已查询到的 Name、IsEnabled、子节点存在状态，再发事件。ChildAdded 从子 provider 发出，ChildRemoved 从根携带被移除节点 ID；在同一测试中记录修改前、修改后树枚举以及通知。固定时钟改成测试进程间的就绪信号。 | 修复前失败、修复后每次树变化及收到的准确参数；原生 x64/x86 提供方均运行。零回调时给出已排除的因素和最小失败复现。 |
| D3 | 主 | 定位 OpsTool 事件断点并最小修复 | 在同会话建立 D1/D2 有效对照后测试 OpsTool。分开检查 provider 激活、监听门禁、发布快照、Raise 结果、外部回调。触发真实导航、运行/停止或模态、关闭期间退订与进程退出。先定位失败层，确认该层有可执行断言后修复。 | x64/x86 分别交复跑命令、阶段时间线、消息来源、发出/收到次数、失败断点，核对触发前查询、新值与去重。把退出码列入验收。若对照未完成，继续 D4/D5。 |
| D4 | 主 | 真实 Scintilla 多编辑器 HWND 生命周期 | 用测试进程中隐藏的专用父窗口，经既有加载器和正常会话入口创建已知数量的真实 Scintilla 子窗。切换、主题重绘、关闭中间标签和整窗重开，检测已关闭 HWND 失效、现存编辑器文本和资源回到基线。发现泄漏或串用后修复。 | 实际父子 HWND、原生库加载、各轮活跃数、关闭后的 IsWindow、GDI 句柄和文本。区分真实子窗层与模型层。 |
| D5 | 主 | SQL 保存模态结束后的焦点恢复 | 在已有窗口测试入口里复现另存为取消与确认结束时导出控件恢复、结果页切换和重复触发。优先通过允许注入的选择器和正常按键分发确定焦点时序。获明确独占授权后补真实模态、Enter 重开、Esc 返回与关闭窗口。 | 每条路径给出操作前后焦点 action、选择器调用次数、RunID 和系统模态窗口/文件层级证据。核心导出服务、结果及 SQL 定位继续由 Core 负责。 |
| D6 | 候补 | 中文输入和查找状态 | 独立验证 IME 组合期间移动焦点、关闭查找、换标签、执行与取消的实际输入序列。注入路径使用真实编辑器 HWND；真实拼音前台单列。 | 文本、UTF-8 选区、消息及焦点时序，复现问题的修前/修后证据。 |
| D7 | 候补 | 仅采集本应用窗口的 DPI 样本 | 开发限定测试 PID/HWND 的取图与验证，拒绝桌面拼入、窗口被裁切或大小不符的结果。生成同一布局逻辑大小的浅色三档截图并记录字体实际命中。 | 截图来源、PID/HWND、客户区、真实或模拟 DPI、字体与关键像素。需有独占桌面才能操作前台；可先用离屏自有窗口完成可复跑验收。 |
| D8 | 候补 | Win7/Win10 候选独立目标机取证 | 用现有构建流程出本线候选，按独立目标机验证首帧、原生编辑和重开；没有目标机时保留候选与手测条件。 | 候选架构与 SHA、系统版本、实际操作、退出码和路径，分别登记当前机与独立目标机。 |
| D9 | 候补 | 异 DPI/RDP 与读屏复核 | 资材到位时用不同缩放多屏或 RDP 验证恢复后几何，另按原生客户端定位结果用 Narrator 验证 SQL 执行/停止名称、焦点及状态。 | 异 DPI、RDP 和读屏各自列结果。只记录测试窗口内容，缺任一环境时提交已完成范围。 |
| D10 | 候补 | GDI 缩放重排与重绘性能 | 利用本线专用窗口连续验证大小、主题、窗口裁切与编辑器区域，明确固定窗口下的无效重绘数量和句柄增量。修复可重现的绘制重复或窗口覆盖，保持 UI 原型。 | 可复跑脚本、尺寸或主题变化顺序、before/after 像素或句柄/重绘数据，确认默认 GDI。 |

## 参考与边界

- day-v21 初版夹具位于 `D:\Codes\DevOpsTool\.cache\day-v21\deepseek-ui\reports\deepseek\day-v21\D1\checks`。新版使用独立子进程接收与有界同步。客户端回调携带新值，旧值在触发前读取。 [MTA 线程要求](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-threading) · [属性回调](https://learn.microsoft.com/en-us/windows/win32/api/uiautomationclient/nf-uiautomationclient-iuiautomationpropertychangedeventhandler-handlepropertychangedevent) · [原生回调示例](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-howto-implement-event-handlers) · [结构变更](https://learn.microsoft.com/en-us/windows/win32/api/uiautomationcore/ne-uiautomationcore-structurechangetype)
- 真实 UIA 投递验收独立于枚举/Invoke/ABI。当前线程、进程退出与焦点分别取证。实验开关保持默认关闭。
- 结果排序、导出核心、SQL 定位由 Core 持续开发。公共路由、依赖和构建需联调时给 Codex 最小复现与建议。保留现有样式、只读安全契约和 Windows 兼容。 [HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md) · [DevTools 对照](../long-run-v7/devtools-reference.md)
