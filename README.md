# OpsTool Demo

这是桌面底座的最小原型。两个 Scintilla 原生子窗口负责编辑。默认 GDI 模式用同一套代码绘制标题栏、按钮、状态栏和测试弹窗，布局按系统 DPI 缩放。标签内的 SQL 是本地示例文本，F5 用于测试 UI 线程投递。

正式工作台的开发范围、验收条目、界面规范和可点击原型见 [开发交接](docs/README.md)。

Agent 从 [开发指南](AGENT.md) 了解项目约定、代码入口和 DevTools 参考路径。

## 桌面验证

1. 双击 `dist/OpsTool-Demo-x64.exe`。32 位系统使用 `dist/OpsTool-Demo-x86.exe`。
2. 从左侧工作区打开「健康检查.sql」并修改文字，然后用 `Ctrl+Tab` 切到「状态汇总.sql」并切回，检查文字和光标是否保留。
3. 在编辑器内按 `F5`，或点击「界面自检」。诊断面板显示本次成功投递数与实际耗时，状态栏显示 `3000/3000 次 UI 投递`。
4. 拖动窗口边框缩放，检查窄窗口下的脚本标签、编辑区和状态栏。点击「说明」检查弹窗是否盖住编辑器。

标准包和 Win7 测试包双击都使用自绘 GDI 界面。可在 PowerShell 中通过 `-render d2d` 单独测试 XCGUI 渲染路径。

```powershell
.\dist\OpsTool-Demo-x64.exe -render gdi
.\dist\OpsTool-Demo-x64.exe -render d2d
```

## 从源码构建

```powershell
.\scripts\build.ps1
```

构建脚本使用本机 Go，关闭 CGO，生成 `amd64` 和 `386` 两个独立的 EXE。构建 Win7 测试包时使用 `-Win7`，通过 `-GoExe` 指定与目标镜像补丁级别匹配的 [XTLS/go-win7 SDK](https://github.com/XTLS/go-win7#compatibility)。

```powershell
.\scripts\build.ps1 -Win7 -GoExe 'C:\SDK\go-win7\bin\go.exe'
```

Win7 测试包输出到 `dist/win7`。双击后，底部显示 `GDI 自绘`。手测使用已更新的 Win7 SP1，DLL 加载需要 KB2533623 提供的功能。Win7 兼容性以目标镜像上的实测为准。 [微软 DLL 加载说明](https://learn.microsoft.com/en-us/windows/win32/api/libloaderapi/nf-libloaderapi-loadlibraryexw)

`-smoke` 会检查两个编辑区的 SQL 高亮，切换两个标签，并验证 3,000 次后台回调的线程归属。GDI 模式还会检查工具栏和状态栏的可见性及尺寸。以下命令从源码运行，便于直接查看输出和退出码。

```powershell
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -smoke -render d2d
```

DLL 嵌入对应架构的 EXE，运行时校验并释放到 `%LOCALAPPDATA%\OpsTool\runtime`。编辑器 DLL 来自 SciTE 4.4.6 的 [64 位归档](https://www.scintilla.org/wscite446.zip)和 [32 位归档](https://www.scintilla.org/wscite32_446.zip)。随产物提供 `THIRD_PARTY_NOTICES.txt`。
