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

先运行定向门禁，再运行全量验收一次。

```powershell
$env:CGO_ENABLED = '0'
go test -v -count=1 -run TestUISpecGate ./cmd/opstool
go vet ./...
go test -count=1 ./internal/...
go test -count=1 ./cmd/opstool
.\scripts\build.ps1 -Arch all
```

在两种架构下分别执行以下冒烟检查，核对退出码均为 0。

```powershell
.\dist\OpsTool-Demo-x64.exe -smoke -render gdi
.\dist\OpsTool-Demo-x64.exe -smoke -module ssh
.\dist\OpsTool-Demo-x86.exe -smoke -render gdi
.\dist\OpsTool-Demo-x86.exe -smoke -module ssh
```

构建默认运行 UI 门禁。`-SkipGate` 仅用于紧急调试。使用以下命令启用推送前门禁。

```sh
git config core.hooksPath .githooks
```

交付记录应包括实际运行环境、门禁结果、GDI 句柄读数和两种架构的 SHA256。
