# 仓库开发规则

现有开发指南、路径索引和验收约定见 [AGENT.md](AGENT.md)。

## UI 开发强制规范

### 修改前

凡修改 `cmd/opstool` 下的界面、绘制、布局、字体、颜色、控件、菜单或弹窗，
动手写代码前必须先阅读 [UI 规范真源](docs/UI_DESIGN_SPEC.md)。
按当前模块的公共组件入口实现，样式数值使用 [设计令牌](cmd/opstool/ui_tokens_windows.go)。

### 一票否决

1. 界面字重仅允许 400 和 700。禁止 500、600 或未经规范授权的字体规格。
2. 业务绘制禁止调用原生 `RoundRect`、`Ellipse`，弹窗禁止 `MessageBoxW`，
   自绘视口禁止在主窗口创建原生 `CreateCaret`。
3. 禁止业务 UI 文件内使用裸 RGB 或十六进制颜色。使用亮暗主题提供的语义色。
4. 单行 EDIT 禁止 `ES_MULTILINE`。使用公用创建入口，并吞掉 Tab 字符消息。
5. 字体、尺寸和圆角使用设计令牌。圆角、圆形、斜线与软阴影使用 SDF 原语。
6. 六个模块保持贴边无外框，SQL、API、SSH 侧栏默认分割线坐标一致。
7. Light/Dark、96–192 DPI、Win7+、Windows amd64/386 均需保留支持。
   交付使用纯 Go，`CGO_ENABLED=0`，不得增加外部依赖。
8. GDI 压测预热后句柄净增长不大于 0。保持三个既有顶栏像素测试严格通过。

### 实现核对

- 顶栏、内容和状态栏按同一客户区布局计算。在 96 DPI 和高 DPI 核对命中区域。
- 新的搜索输入复用 EDIT 子类占位绘制。外壳、原生输入使用同一底色。
- 新确认框使用共用自绘模态，默认选择取消。关闭时还原键盘焦点。
- 新菜单使用面板语义色和正文、分组标题令牌。
- 新字体、颜色和尺寸先补令牌，再迁移调用点。静态白名单限于渲染适配、
  主题定义和终端色板。新增例外必须说明具体职责和范围。

### 验收命令

#### 不打扰工作桌面

日常 Windows 界面测试使用 `.\scripts\run-test-hidden.ps1`，定向用例可追加 `-run '^TestUIIsolation$'`。脚本调用包级 `go test`，保留 Go 的日志、筛选和退出码。IDE、构建脚本和推送门禁直接跑包测试时也由 `TestMain` 强制隔离。不得用单文件测试、直接启动正常工作台或切换桌面的方式代替自动化自检。

- 测试和 `-smoke`、`-paintprobe`、`-keyboardprobe` 在独立桌面运行。无法创建桌面、加入 Job 或验证非输入桌面时停止。不要设置内部变量 `WINUI_CHECK_DESKTOP`。
- 常规测试只使用进程内文本剪贴板。单独运行 `.\scripts\run-test-hidden.ps1 -NativeClipboard` 检查非交互窗口站的 Win32 剪贴板。不要为全量测试全局设置 `OPSTOOL_TEST_SYSTEM_CLIPBOARD`。原生测试遇到系统拒绝访问时保留错误，不使用工作桌面的剪贴板。
- 后台测试可验证控件、消息处理和输入法状态机。真实前台归属、交互式候选窗、远程剪贴板重定向需在专用交互会话手工复核。记录跳过项，不计为实机通过。

先运行定向门禁，再运行全量验收一次。根模块的 Go 命令不会进入 [WinUI 独立模块](framework/winui/README.md)，需单独运行框架脚本。

```powershell
$env:CGO_ENABLED = '0'
.\scripts\run-test-hidden.ps1 -run '^(TestUIIsolation|TestUISpecGate)$'
.\scripts\test-winui.ps1
go vet ./...
go test -count=1 ./internal/...
.\scripts\run-test-hidden.ps1
.\scripts\build.ps1 -Arch all -Release
```

### Windows 正式交付

1. 从已提交、干净的本地 main 运行上面的正式构建命令。每次新建独立目录
   `dist\releases\<提交短码>-<时间戳>`。双架构通过后同步到项目 `dist` 根目录并复核完整性与哈希。
   开发构建直接写入 `dist`，Win7 使用 `dist\win7`。多工作树可通过本地 Git 配置 `opstool.projectDirectory` 指定项目根目录。
   正式交付禁止使用 `-SkipGate`。
2. 编译前检查输出目录，编译后逐个检查 EXE 的 Windows 强制完整性标签。
   低于中等完整性或无法读取安全信息时停止。不得降低数据目录权限、删除实例锁、
   要求管理员启动或关闭安全软件。相同 SHA256 不代表完整性标签相同。
3. 保持当前用户的 Windows 默认 `TEMP`、`TMP` 和 `LOCALAPPDATA`。双架构均运行
   `-smoke -render gdi` 及 SSH、API、资产模块冒烟。禁止临时重定向目录使检查通过。
4. 双架构均执行 `-workspace-check`，以无截断读写方式打开默认工作区已有实例文件，
   在默认工作区内创建临时子目录，执行真实初始化、加锁、关闭和清理。不抢占已有实例，
   不改写用户的业务记录。此项独立于使用模拟数据的 `-smoke`。
5. 只有检查全部通过且生成 `REVISION.txt` 和 `SHA256SUMS.txt` 后才可交付。
   失败时保留上一版可用产物，修正原因后重新构建。

使用以下命令启用推送前门禁。

```sh
git config core.hooksPath .githooks
```

交付记录应包括实际运行环境、门禁结果、GDI 句柄读数和两种架构的 SHA256。
