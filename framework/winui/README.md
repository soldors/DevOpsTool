# WinUI

面向 Windows 桌面程序的纯 Go 框架。`host` 管理无边框窗口、消息循环、DPI、输入和后台任务投递。`gfx` 提供离屏位图、抗锯齿线段与圆、渐变面积、字体与中英混排、图标和主题。`widget` 提供可复用的交互控件和图表。

模块路径为 `github.com/soldors/winui`，目前随源码分发，使用本地 `replace`，尚未发布远端版本。复制本目录即可使用。需要 Go 1.26.0 或更高版本、Windows amd64 或 386，唯一外部模块为 `golang.org/x/sys`。首次构建需获取该依赖或使用已有模块缓存。

## 从这里开始（本地未发布版本）

本模块**尚未公开发行**，没有可用的公网模块下载地址或版本标签；不要在脚本中写 `go get` 公网地址。新项目把本目录作为本地源码模块，通过相对路径 `replace` 使用本机已缓存的 Go 依赖（离线时 `GOPROXY=off`、`GOWORK=off`、`GOTOOLCHAIN=local`、`CGO_ENABLED=0`）。需要 PowerShell 与 Go 1.26.0+；Win7 目标另用 XTLS/go-win7 补丁 SDK。

| 目标 | 先读 | 交付入口 |
| --- | --- | --- |
| 第一次创建并运行项目 | [快速入门](docs/QUICKSTART.md)（带空格/中文路径、启动、双架构构建、`-smoke`、错误处理） | `.\scripts\new-winui-project.ps1` |
| 按业务场景选控件/API | [组件场景手册](docs/COMPONENTS.md)（窗口、主题字体 DPI、P35 布局、表单/IME、P36 键盘无障碍高对比度、菜单弹窗、表格、文本日志、树卡片、图表图片、文件选窗、后台任务） | 对应 `examples/` 与 `uitest/` 源码 |
| 选择项目模板 | [项目模板](docs/TEMPLATES.md)（Minimal 与 Workbench 文件/字段/导航/验证） | `-Template Minimal` 或 `-Template Workbench` |
| 让 AI Agent 独立开发 | [AI Agent 开发指南](docs/AGENT_GUIDE.md)（架构约束、可复制任务提示词、维护/消费分工、排查） | 生成后的独立项目 |
| 维护框架或查看公开声明 | [AGENTS.md](AGENTS.md)、[API 指南](docs/API.md)、[公开声明](docs/REFERENCE.md) | `.\scripts\test-winui.ps1` |

两条可直接复制的创建命令（详见[模板文档](docs/TEMPLATES.md)，参数支持空格与中文路径）：

```powershell
$env:CGO_ENABLED='0'; $env:GOWORK='off'; $env:GOPROXY='off'; $env:GOTOOLCHAIN='local'
.\scripts\new-winui-project.ps1 -ProjectDir '..\我的 工具' -Module example.org/tools/minimal -WinUI .
.\scripts\new-winui-project.ps1 -ProjectDir '..\我的 工作台' -Module example.org/tools/workbench -WinUI . -Template Workbench
```

生成项目与框架的自动化测试/自检都在隔离私有桌面执行（`host.RunChecks`），不会在普通桌面弹窗、抢焦点或访问真实剪贴板/业务数据；直接启动生成的 exe 才是交互使用。完整框架验证使用 `.\scripts\test-winui.ps1`，Win7 目标用 `.\scripts\test-winui.ps1 -Win7 -GoExe <补丁 go.exe>`；Win7 补丁工具链门禁不等同真实 Win7 实机测试。许可、远端地址、版本与签名仍待项目所有者确认。

## 运行示例

接入请参阅 [API 指南](docs/API.md)、[公开声明](docs/REFERENCE.md) 和 [P31 兼容性说明](docs/COMPATIBILITY.md)。[本地打包说明](docs/RELEASE.md) 包括 `v0.1.0-rc.1` 本地候选演练入口、离线验证、独立仓库准备清单、实机验收矩阵与回退步骤；该候选仅用于本地演练，尚未正式发布。

### WinUI Gallery 控件展示

在框架目录执行以下命令。第一条编译展示程序，第二条在独立桌面检查各页。

~~~powershell
$env:CGO_ENABLED = '0'
go build -trimpath -ldflags '-s -w -H=windowsgui' -o WinUI-Gallery.exe ./examples/gallery
go run ./examples/gallery -smoke
~~~

打开 `WinUI-Gallery.exe`，用侧栏切换九个示例页。“日志与差异”使用本地示例数据，可体验行选择、复制和滚动条拖拽。窄窗下用左上角下拉菜单切页。每页都能切换主题、操作控件和复制代码片段。

- 「表单输入」可测试数字步进、密码遮罩、多行输入及错误聚焦。示例仅用于演示，请勿输入真实密码。
- 「搜索与选择」输入城市名称片段后按回车，使用方向键选择，再按回车确认。
- 「虚拟表格」按需显示 100 万条模拟记录。单击编号表头排序，双击城市单元格修改，回车保存，Esc 取消。按 Ctrl 或 Shift 多选，Ctrl+C 复制为制表符分隔的文本。修改只保存在当前窗口。
- 「消息与选窗」可体验文件和目录选择、确认框、日期与时间选择。自动化用例不打开系统选窗。

### 离线工单浏览器

在模块根目录执行 `go build -ldflags="-s -w -H=windowsgui" -o WinUI-Controls.exe ./examples/controls`。自动验收使用 `go run ./examples/controls -smoke`，在独立桌面运行。无需数据库或外部服务。

1. 在左侧展开团队，在顶部切换 100 万或 1 千条模拟记录，勾选待处理。点击编号表头切换顺序，拖动表头分隔线调整列宽。
2. 滚轮或拖动滚动条跳到末页，选中一行后右键复制编号。也可按菜单键，用方向键和 Enter 确认，Esc 取消。粘贴定位仅在当前筛选结果中查找。
3. 选择文件只显示文件名，不读取内容。悬停数据量按钮查看操作提示，操作结果在窗口内短暂显示。切换深色时保留当前选择。
4. 拖动团队与列表间的分隔线。选中工单，按「查看详情」打开独立标签，切回列表可继续打开其他工单。点击 × 关闭详情，使用左右箭头翻阅超出的标签。窄窗命令收进「更多」。
5. 双击工单行，或进入详情后点击「编辑备注」。按回车或点击「应用」后按工单编号保存在本窗口内，清空再应用即删除。取消或关闭弹窗会保留原备注。退出程序后不留存。

数据控件只请求视口内的完整行。用 `TableRows` 提供稳定主键及指定列的文本，调用方保留排序结果和列宽。把拖动消息传给 `Table.Resize`，通过 `Table.Row`、`Table.Header` 解析点击。树使用前序数组，`Tree.Reset` 校验深度和唯一键，`Toggle` 改变展开状态。过滤或替换数据后由调用方决定是否清除选择。长列表也可单独使用 `ListRange`。

在窗口线程调用 `Window.CopyText` 或 `ReadText`，同时处理提交错误和异步回调错误。每窗仅允许一个任务。只在打开剪贴板失败时退避重试。三秒仍无结果会报告超时，操作结果未知，原生调用返回前继续拒绝新任务。销毁窗口后丢弃未执行回调。用 `ChooseFile` 的布尔返回值区分取消和成功，另行检查错误。

### 独立资源监控

在模块目录运行以下命令。第一条构建命令生成可双击的程序，最后一条在独立桌面上验证两个窗口能收到真实采样并退出。

```powershell
$env:CGO_ENABLED = '0'
$env:GOWORK = 'off'
go build -trimpath -ldflags '-s -w -H=windowsgui' -o WinUI-Monitor.exe ./examples/monitor
go run ./examples/monitor -smoke
```

运行 `WinUI-Monitor.exe`，或加 `-dark` 以深色启动。拖动标题栏移动窗口，双击标题栏最大化或还原。工具栏可暂停、切换主题、新建窗口，也可用 Tab 和 Shift+Tab 选中按钮，按回车或空格触发。悬停曲线查看对应时刻的读数。每扇窗口独立采样，关闭最后一扇窗口后程序退出。

CPU 使用率和网络速率需要相邻两次采样。内存与系统盘以 GiB 显示，网络以 MB/s 显示，按在线、非回环、非隧道网卡分别求差再合计，包含符合条件的虚拟网卡。停采、计数器重置或数据不可用会留下空隙。示例仅读取本机系统计数器，无需数据库或 OpsTool。

### 进程与设置

- 工具栏的「每 1 秒」下拉按钮可直接修改采样周期。支持上下键、Home、End、回车和空格，按 Esc 或 Tab 退出。点击菜单外的区域会关闭菜单。
- 选择「进程」后，输入名称或 PID 的一部分即可过滤。名称忽略大小写，列表保留无权读取内存的进程，工作集一栏显示「—」。点击列标题排序，再次点击反向排序。使用滚轮、右侧滚动条或下方翻页按钮浏览。
- 进程列表只在该页打开时刷新。暂停后保留快照，暂停状态下首次进入进程页读取一次。切回概览会停止枚举，保留搜索条件。采集只读取本地进程名称、PID、线程数和工作集大小。
- 「设置」可以修改窗口名称和刷新间隔（1、2、5 秒）。点击「应用」后只影响当前窗口，关闭窗口后不保留。暂停期间修改设置不会恢复采样。重新采样后需要两个相邻读数才能显示 CPU 与网络速率。
- 搜索框中按 Esc 会先取消输入法组合，没有组合时清空搜索。设置弹窗中按 Esc 取消组合，再按一次关闭弹窗。点击「取消」或关闭按钮会丢弃未应用的修改。

### 离屏绘图

在本目录执行以下命令。示例通过内存 DIB 生成带中文标题和箭头图标的折线图，无需数据库、窗口或额外的 UI DLL。输出文件已存在时会退出，换一个文件名即可。

```powershell
$env:CGO_ENABLED = '0'
$env:GOWORK = 'off'
go run ./examples/hello -out "$env:TEMP/winui-light.png"
go run ./examples/hello -dark -out "$env:TEMP/winui-dark.png"
```

## 自动化桌面测试

把下面的入口放在消费方包的 `isolation_windows_test.go`，替换包名。已有 `TestMain` 的项目把初始化、测试和清理都放在回调中。普通应用启动不经过该入口。

```go
package example

import (
    "os"
    "testing"

    "github.com/soldors/winui/host"
)

func TestMain(m *testing.M) { os.Exit(host.RunChecks(0, m.Run)) }
```

`RunChecks` 在新建的非输入桌面重启本程序，以 Job Object 管理进程树并透传退出码。测试子进程会验证桌面名称、输入状态和 Job 归属。超时设为 0 时由 Go 测试框架处理，应用自检可传入正的超时时间。若 Windows 不支持外层 Job 嵌套、权限不足或环境校验失败，入口直接报错。

独立桌面仍共享原窗口站的剪贴板。常规回调应注入内存剪贴板，并避免调用原生剪切、复制和粘贴。只有专门的原生剪贴板检查使用 `host.RunClipboardChecks`，它会另选非交互窗口站。该窗口站不适合窗口可见性和屏幕绘制测试，系统也可能限制剪贴板访问。

普通测试子进程会请求关闭本进程的系统输入法，以免后台激活窗口时等待交互服务。测试可发送合成输入消息。真实输入法和系统前台切换需另行在专用交互会话验证。

## 接入其他项目

新项目可按[离线快速接入](docs/QUICKSTART.md)用模板生成。已有项目可沿用下面的手工接入方式。

在已有 Go 项目的根目录执行以下命令，把路径替换为本目录的实际位置。

```powershell
go mod edit '-require=github.com/soldors/winui@v0.0.0'
go mod edit '-replace=github.com/soldors/winui=../winui'
```

在新项目的 `main_windows.go` 中使用公开包，再运行 `go mod tidy`。下面是一个可点击并切换主题的窗口。

```go
package main

import (
    "log"
    "github.com/soldors/winui/gfx"
    "github.com/soldors/winui/host"
    "github.com/soldors/winui/widget"
)

type page struct{ dark bool }
const themeCommand host.CommandID = 1

func (p *page) Draw(f *host.Frame) {
    b := f.Bounds
    b.Left += f.Px(20)
    b.Top += f.Px(20)
    b.Right, b.Bottom = b.Left+f.Px(128), b.Top+f.Px(32)
    widget.Button(f, f.ID(1), themeCommand, b, "切换主题", widget.Primary)
}

func (p *page) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
    if cmd == themeCommand {
        p.dark = !p.dark
        w.SetTheme(gfx.DefaultTheme(p.dark))
    }
}

func main() {
    err := host.Run(func(a *host.App) error {
        _, err := a.Open(host.Options{Title: "WinUI", Width: 480, Height: 320}, &page{})
        return err
    })
    if err != nil { log.Fatal(err) }
}
```

`host.Run` 锁定 UI 线程并处理消息，返回前销毁剩余窗口。后台工作通过 `Window.Post` 投递到所属窗口，通过 `Window.Done()` 接收关闭通知。绘图期间仅借用 `Frame`。多窗口和采样的完整实现见 [monitor](examples/monitor/main_windows.go)。

已有原生窗口也可直接使用绘图包。例如在已经锁定 UI 线程的绘制函数中，为目标 HDC 画一条强调线。

```go
import "github.com/soldors/winui/gfx"

func draw(dc uintptr, raster *gfx.Raster, dark bool) {
    theme := gfx.DefaultTheme(dark)
    raster.Line(dc, gfx.Point{X: 4, Y: 30}, gfx.Point{X: 68, Y: 8}, theme.Accent, 2)
}
```

每个窗口持有一个 `gfx.Raster`，零值可用，在该窗口销毁时调用 `Close()`。完整的线程绑定、资源释放与 PNG 写出见 [hello](examples/hello/main_windows.go)。本地路径只对本机有效，团队项目宜使用仓内相对路径。独立仓库发布后再改用真实版本并移除 `replace`。

## 字体、测量和图标

下面的例子演示一次完整的资源生命周期。在实际窗口中，将字体集、光栅器和图标缓存保留到窗口关闭，避免每帧创建。在锁定的 UI 线程调用。

```go
func drawLabel(dc uintptr, dpi int32, dark bool) {
    theme := gfx.NewTheme(dark, gfx.Green)
    fonts := gfx.NewFontSet(dpi, gfx.QualityStandard)
    defer fonts.Close()
    var icons gfx.IconCache
    defer icons.Close()
    var raster gfx.Raster
    defer raster.Close()

    px := func(v int32) int32 { return (v*dpi + 48) / 96 }
    label := fonts.Font(gfx.FontMono)
    width, height := label.MeasureText(0, "内存 32 MB")
    box := gfx.Rect{Left: px(24), Right: px(24)+width, Bottom: height}
    label.DrawText(dc, box, theme.Text, "内存 32 MB", gfx.AlignLeft)
    icons.Draw(dc, gfx.Rect{Right: px(16), Bottom: px(16)}, 1, theme.Accent,
        func(target uintptr, bounds gfx.Rect, ink gfx.Color) {
            raster.Glyph(target, bounds, gfx.GlyphCheck, ink)
        })
}
```

- `MeasureText(0, text)` 在绘制消息以外可用，返回物理像素宽高。已有 DC 时可直接传入。单行绘制支持左右对齐、居中与末尾省略，折行使用 `WrappedHeight` 和 `DrawWrapped`。
- 表格 12.5 逻辑像素使用 `FontTable` 和 `FontTableMono`。自定义字体用 `FontSet.Face` 配合 `FontSpec.SizeTenths`。所有借用的 HFONT 随字体集关闭失效。
- 主色可选 `Indigo`、`Blue`、`Green`，通过 `NewTheme` 统一生成悬停、按下、选区和按钮色。卡片及背景使用主题字段，工具面板可用 `theme.Layers` 下的文字和背景配对。
- 同一图形使用固定的 `IconID`。缓存按编号、物理边长与颜色区分。图标绘制回调必须用传入的目标、矩形和墨色绘制，缓存命中时不会调用。内置图形包括加号、最小化、关闭、勾选、上下箭头、向右及向下展开。自定义图标用 `NewIconGrid` 将设计坐标映射到像素。

## 在窗口中使用原生输入框

为每个输入框在视图结构体中保存独立的 `host.Edit`，例如 `query host.Edit`。在 `Draw` 中根据当前 DPI 和视口计算矩形。下面的 `p.query` 随视图保存，过滤时读取 `p.query.Value`。

```go
p.query.Placeholder = "搜索进程名称或 PID"
box := f.Bounds
box.Left += f.Px(12)
box.Right -= f.Px(12)
box.Top += f.Px(8)
box.Bottom = box.Top + f.Px(22)
f.Fill(box, f.Theme.Search)
if _, err := f.Edit(f.ID(10), &p.query, box, f.Bounds); err != nil {
    f.Text(box, gfx.FontSub, f.Theme.Danger, "输入框暂不可用", gfx.AlignLeft)
}
```

其他原生控件通过 `Frame.MountChild` 传入长期持有的 `*host.NativeChild`。宿主负责定位、裁剪和销毁。鼠标滚轮通过可选的 `host.WheelView` 接收。调用 `Window.OpenModal` 打开只禁用当前所属窗口的弹窗，它会立即返回并继续使用现有消息循环。完整示例见 [进程页](examples/monitor/process_view_windows.go) 和 [监控设置](examples/monitor/settings_windows.go)。

## 复用控件

| 接口 | 用法 |
| --- | --- |
| `Button`、`Tabs` | 用稳定 ID 和命令号登记控件。按钮样式可以组合 Selected、Primary、Disabled 和 Dropdown。标签组内的命令号必须唯一。 |
| `TextField` | 传入长期持有的 `*host.Edit` 和外框，控件绘制边框并在内部挂载原生输入框。 |
| `OpenMenu` | 在 Activate 中传入窗口、按钮 ID 和一组 MenuItem。命令号唯一且非零。打开时复制菜单项，选中后通过同一 Activate 分发。长菜单用滚轮、方向键、Home 和 End 导航，连一项都放不下时关闭。 |
| `Layout` | 按 Horizontal 或 Vertical 划分物理矩形。Track.Min 和 gap 用逻辑像素，Grow 分配余量。空间不足时先缩间距再等比例压缩最小尺寸。传回上次结果复用存储。 |
| `Split` | Draw 返回两块面板区域。将专属分隔命令的 DragView 消息转给 Drag，按键激活可复位 Fraction。 |
| `TabBar` | Pages 中的选择与关闭命令相互独立，Close 为零固定页面。将命令交给 Handle，关闭当前页后优先选择右邻页。前后翻页命令也需唯一。 |
| `Toolbar` | 指定按逻辑像素计的宽度，零值自动测量。放不下的普通命令进入更多菜单，收到对应命令后调用 OpenMore。 |
| `ScrollBar` | 调用 Draw 传入总行数、可见行数和偏移量。在视图的 Drag 方法中用 `bar.Drag(point.Y, start)` 更新偏移。 |
| `Panel`、`Plot` | 按物理像素绘制圆角面板和折线面积图。Plot 可复用，按 X 顺序传入 PlotPoint。使用 Break 断开缺失数据前后的连线。 |

实际接入见 [刷新间隔菜单](examples/monitor/settings_windows.go)、[滚动条和输入框](examples/monitor/process_view_windows.go) 和 [监控曲线](examples/monitor/draw_windows.go)。

## 验证

```powershell
.\scripts\test-winui.ps1
.\scripts\test-winui.ps1 -Win7 -GoExe $env:WIN7_GO_EXE
```

第二条命令需要安装 XTLS/go-win7 工具链。两条命令各自检查 amd64、386 下的依赖、vet、构建、测试、双窗口绘制与资源回收。外部项目测试在临时目录创建独立模块，禁止使用工作区和在线模块代理，运行 hello 后解码 PNG 核对像素。Win7 补丁工具链的验证仍需配合目标系统上的实机测试。

本地候选演练入口为 `.\scripts\p31-candidate.ps1 -Mode Full -Version 'v0.1.0-rc.1' -Baseline <基线> -OutDir <模块外新空目录> -Win7GoExe <Win7 SDK>`；使用 `-Mode Validate` 可只做版本、基线、归档与接口差异快检。它复用上述门禁并增加独立模板消费与机器可读报告，详见 [本地打包说明](docs/RELEASE.md#p31-本地候选演练入口v010-rc1未正式发布)。

更多说明见 [绘图与资源约定](docs/UI_DESIGN_SPEC.md) 和 [变更记录](CHANGELOG.md)。
