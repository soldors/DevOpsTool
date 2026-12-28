# WinUI

面向 Windows 桌面程序的纯 Go 绘图模块。当前提供离屏位图、抗锯齿线段与圆、渐变面积、语义主题和 UI 测试。窗口宿主、字体排版和交互控件尚未开放。

模块路径为 `github.com/soldors/winui`，目前随源码分发，使用本地 `replace`，尚未发布远端版本。复制本目录即可使用。需要 Go 1.26.0 或更高版本、Windows amd64 或 386，唯一外部模块为 `golang.org/x/sys`。首次构建需获取该依赖或使用已有模块缓存。

## 运行示例

在本目录执行以下命令。示例通过内存 DIB 生成折线图，无需数据库、窗口或额外的 UI DLL。输出文件已存在时会退出，换一个文件名即可。

```powershell
$env:CGO_ENABLED = '0'
$env:GOWORK = 'off'
go run ./examples/hello -out "$env:TEMP/winui-light.png"
go run ./examples/hello -dark -out "$env:TEMP/winui-dark.png"
```

## 接入其他项目

在已有 Go 项目的根目录执行以下命令，把路径替换为本目录的实际位置。

```powershell
go mod edit '-require=github.com/soldors/winui@v0.0.0'
go mod edit '-replace=github.com/soldors/winui=D:/Codes/DevOpsTool/framework/winui'
```

先在 Windows 源文件中使用公开包，再运行 `go mod tidy`。例如在已经锁定 UI 线程的绘制函数中，为目标 HDC 画一条强调线。

```go
import "github.com/soldors/winui/gfx"

func draw(dc uintptr, raster *gfx.Raster, dark bool) {
    theme := gfx.DefaultTheme(dark)
    raster.Line(dc, gfx.Point{X: 4, Y: 30}, gfx.Point{X: 68, Y: 8}, theme.Accent, 2)
}
```

每个窗口持有一个 `gfx.Raster`，零值可用，在该窗口销毁时调用 `Close()`。完整的线程绑定、资源释放与 PNG 写出见 [hello](examples/hello/main_windows.go)。本地路径只对本机有效，团队项目宜使用仓内相对路径。独立仓库发布后再改用真实版本并移除 `replace`。

## 验证

```powershell
.\scripts\test-winui.ps1
.\scripts\test-winui.ps1 -Win7 -GoExe 'C:\SDK\go-win7\bin\go.exe'
```

第二条命令需要安装 XTLS/go-win7 工具链。两条命令各自检查 amd64、386 下的依赖、vet、构建、测试、双窗口绘制与资源回收。外部项目测试在临时目录创建独立模块，禁止使用工作区和在线模块代理，运行 hello 后解码 PNG 核对像素。Win7 补丁工具链的验证仍需配合目标系统上的实机测试。

更多说明见 [绘图与资源约定](docs/UI_DESIGN_SPEC.md) 和 [变更记录](CHANGELOG.md)。
