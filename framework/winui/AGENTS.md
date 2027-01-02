# WinUI 开发约定

先读 [绘图与资源约定](docs/UI_DESIGN_SPEC.md)。在本目录独立构建和测试。保持纯 Go、CGO_ENABLED=0、Windows amd64/386 和 Win7 补丁工具链兼容性。

- v0.1 已有五个库包。生产依赖由 widget 到 host、gfx、internal/win32 逐层向下，uitest 仅供测试。通用控件放在 widget，采样与进程等业务逻辑留在示例。
- 新增浮层通过 Window.OpenOverlay 登记，复用窗口消息循环和命中逻辑。避免重复捕获鼠标。保持浮层遮挡、键盘、关闭还焦及原生子窗区域回归通过。
- 新的 Windows 界面测试包在 TestMain 中通过 host.RunChecks 执行。禁止切换到输入桌面，禁止在普通测试中操作系统剪贴板。
- examples 下只放使用公开运行时 API 的命令。禁止依赖消费方项目、全局活动窗口、全局 DPI 和跨窗口可变图形缓存。
- 原生子窗使用 Frame.Edit 或 Frame.MountChild 按帧登记，控件状态保存在所属视图。OpenModal 不另启消息循环。保持子窗首帧、裁剪、焦点与输入法组合测试通过。
- 改动公共接口时同步更新示例、使用说明和变更记录，保留独立模块消费测试。
- 从模块根目录运行 `.\scripts\test-winui.ps1`。交付 Win7 版本时另用 XTLS/go-win7 运行 `.\scripts\test-winui.ps1 -Win7 -GoExe <go.exe路径>`。

## 开始开发前必读

- 新项目或业务功能：依次读 [README 接入路径](README.md#从这里开始本地未发布版本)、[快速入门](docs/QUICKSTART.md)、[组件场景手册](docs/COMPONENTS.md)、[项目模板](docs/TEMPLATES.md) 和 [AI Agent 开发指南](docs/AGENT_GUIDE.md)。只凭本目录与业务需求工作，不引用 OpsTool 主仓、其他工作树或本机绝对目录；未公开发行，只使用本地 `replace` 和缓存依赖。
- 框架维护：先读 [AGENT_GUIDE 的维护边界](docs/AGENT_GUIDE.md#1-角色边界)、[API 指南](docs/API.md)、[兼容性说明](docs/COMPATIBILITY.md) 与相关专题（如 [布局](docs/LAYOUT.md)、[表格工作流](docs/TABLE_WORKFLOW.md)、[无障碍](docs/ACCESSIBILITY.md)）。

## 分层与状态硬约束

1. 五包只有单向依赖：`widget -> host -> gfx -> internal/win32`，`uitest` 只供测试。示例/模板只导入公开 `gfx`/`host`/`widget` 与标准库/自身包；不引入新外部依赖，不改 `go.mod`/`go.sum`、已冻结公开 API、`REFERENCE.md` 快照或共享验收阈值。
2. UI 状态在 `host.Run`/窗口视图实例内；`Frame`、DC、字体、光栅、HWND 只在 UI 线程当前帧/命令使用。后台任务不持 `Frame`、不直接改控件或调用窗口 API，只通过 `Window.Post` 回 UI、`Window.Done` 退出，并核对源/请求代次；关闭时取消任务、清理临时文件与自有句柄/goroutine。
3. 所有控件/列表行/表格列/节点/选区使用非零且稳定 ID（业务键），不按屏幕序号；命令号非零且作用域内唯一。`Draw` 只登记本帧命中与绘制，不启动后台工作、不打开弹窗/选窗、不修改系统设置。
4. 原生 `host.Edit` 长期保存在视图，每帧传同一指针及正确视口；IME 组合优先于 Esc/Enter/Tab，不把预编辑文本写入模型或日志；密码、令牌、剪贴板、真实日志/配置、敏感路径不进入示例、测试、日志或状态文本。只读默认；写操作需明确业务意图与确认。
5. 使用主题语义色（禁止裸 RGB/十六进制颜色）和 400/700 字重；尺寸按 96 DPI 逻辑值经 `Frame.Px` 换算一次；布局矩形同时用于绘制、命中、原生子窗和裁剪。验证浅/深主题、96/144/192 DPI、窄窗/缩放；动画由 `WakeAt` 驱动，禁止无主 goroutine/ticker。
6. 新控件/浮层/原生子窗保持焦点、输入法、Tab/方向键导航、关闭还焦、裁剪和只读无障碍契约；高对比度能力须显式启用；作用域快捷键冲突用 `ShortcutConflictError` 处理。句柄门禁在预热后同状态比较，GDI/USER 净增长必须 ≤0，不强制 GC/裁剪工作集。
7. 所有创建窗口的自动化测试与 `-smoke` 走 `host.RunChecks` 隔离桌面，使用合成数据和临时目录；不切换到交互前台、不弹用户桌面窗口、不操作真实剪贴板/系统文件选窗。测试继承当前 Go 工具链与 GOARCH，不能在 Go 测试里递归运行整套框架门禁；Win7 用补丁 SDK 单独验证并注明工具链≠实机。

## 模板与生成器维护

- `scripts/new-winui-project.ps1` 的旧参数与 `Minimal` 默认行为/P24 输出契约（`go.mod`、`go.sum`、`main_windows.go`）必须保留；`-Template Workbench` 使用 `templates/workbench/` 多文件模板。模板只含公开接口、合成数据和隔离 `-smoke` 断言，不复制业务实现。
- 生成器必须支持 PowerShell 5.1/7、空格/中文路径、同盘暂存后原子发布、源目录/重解析点/非空目标/重叠/非法模块名拒绝，以及失败只清理本次创建对象；跨盘 replace 维持兼容并记录在 [TEMPLATES.md](docs/TEMPLATES.md)。
- 修改生成器/模板时同步更新 `docs/TEMPLATES.md`、`docs/QUICKSTART.md`、`docs/COMPONENTS.md`/`AGENT_GUIDE.md` 相关说明，运行 `TestP24NewProject` 与 `TestP39*`（双架构、离线消费、隔离 smoke），并执行 `.\scripts\test-winui.ps1` 与 `-Win7` 门禁。
- 文档链接使用模块内相对路径（框架可脱离主仓独立阅读）；不要在文档/模板写本机绝对目录、公司数据或公网下载未发布模块的步骤。公共接口或行为变化同步示例、模板、文档、`CHANGELOG.md`，由 `uitest` 生成/复核 `REFERENCE.md`，不得手改声明快照。

## 可复制任务提示词（业务 Agent）

完整提示词与维护版见 [docs/AGENT_GUIDE.md](docs/AGENT_GUIDE.md#3-可直接复制的业务任务提示词)。最小版本：

```text
使用本地 WinUI 框架目录 {框架目录} 为业务需求 {业务需求} 创建独立项目 {项目目录}（模块 {module}，模板 Minimal 或 Workbench）。
先读框架目录的 AGENTS.md、README.md、docs/QUICKSTART.md、docs/COMPONENTS.md、docs/TEMPLATES.md、docs/AGENT_GUIDE.md；只用生成器创建项目，不改框架、不联网、不访问真实数据/剪贴板/系统设置。
遵守线程亲和、稳定 ID、IME/焦点、异步代次、只读隐私、主题语义色与 96/144/192 DPI、句柄回收和 host.RunChecks 隔离测试；输出构建/测试/-smoke/双架构结果、文件清单与未覆盖项。不合并或推送。
```
