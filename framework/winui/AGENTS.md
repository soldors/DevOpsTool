# WinUI 开发约定

先读 [绘图与资源约定](docs/UI_DESIGN_SPEC.md)。在本目录独立构建和测试。保持纯 Go、CGO_ENABLED=0、Windows amd64/386 和 Win7 补丁工具链兼容性。

- v0.1 已有五个库包。生产依赖由 widget 到 host、gfx、internal/win32 逐层向下，uitest 仅供测试。通用控件放在 widget，采样与进程等业务逻辑留在示例。
- 新增浮层通过 Window.OpenOverlay 登记，复用窗口消息循环和命中逻辑。避免重复捕获鼠标。保持浮层遮挡、键盘、关闭还焦及原生子窗区域回归通过。
- 新的 Windows 界面测试包在 TestMain 中通过 host.RunChecks 执行。禁止切换到输入桌面，禁止在普通测试中操作系统剪贴板。
- examples 下只放使用公开运行时 API 的命令。禁止依赖消费方项目、全局活动窗口、全局 DPI 和跨窗口可变图形缓存。
- 原生子窗使用 Frame.Edit 或 Frame.MountChild 按帧登记，控件状态保存在所属视图。OpenModal 不另启消息循环。保持子窗首帧、裁剪、焦点与输入法组合测试通过。
- 改动公共接口时同步更新示例、使用说明和变更记录，保留独立模块消费测试。
- 从模块根目录运行 `.\scripts\test-winui.ps1`。交付 Win7 版本时另用 XTLS/go-win7 运行 `.\scripts\test-winui.ps1 -Win7 -GoExe <go.exe路径>`。
