# 用 WinUI 创建独立桌面工具

WinUI 目前是**未公开发行的本地 Go 模块**（模块路径 `github.com/soldors/winui`），通过本地 `replace` 引用，不从公网模块代理下载。准备 Windows、PowerShell 7（兼容 Windows PowerShell 5.1 的生成器命令）与 Go 1.26.0 或更新兼容工具链；支持 Windows amd64 与 386，必须 `CGO_ENABLED=0`。Win7 SP1 目标另备 XTLS/go-win7 补丁 SDK（`-GoExe` 指向其 `go.exe`）。许可与正式发布地址尚待项目所有者确认。

先读[组件场景手册](COMPONENTS.md)、[项目模板](TEMPLATES.md)和[AI Agent 开发指南](AGENT_GUIDE.md)；完整公开声明见[REFERENCE.md](REFERENCE.md)。

## 1. 准备离线源码与依赖缓存

框架目录应是完整本地源码（`go.mod`、`go.sum`、`gfx/`、`host/`、`widget/`、`internal/win32/`、`templates/`、`scripts/new-winui-project.ps1` 等）。源码包不含 Go SDK 与模块缓存。`github.com/soldors/winui` 是本地主模块（不下载），只有已发布的 `golang.org/x/sys` 需要缓存：在能联网的构建机准备一次（不要把未发布的 WinUI 写成公网下载步骤），或把同版本已有缓存带到离线机：

```powershell
# 在 framework/winui 目录执行；在其他目录可先设 $winui = (Resolve-Path -LiteralPath '..\winui').Path
$winui = (Get-Location).Path
Push-Location -LiteralPath $winui
try {
    $env:GOWORK='off'; $env:CGO_ENABLED='0'; $env:GOTOOLCHAIN='local'
    go version                         # 应报告 go1.26.0 或更新兼容版本
    go mod download                    # 联网构建机执行；只准备 go.mod 中的已发布依赖
    go mod verify
} finally { Pop-Location }
```

只有 `golang.org/x/sys` 是框架的间接外部依赖（已由 `go.sum` 固定）。离线机器不需要重跑下载，确认 `$env:GOPROXY='off'` 后直接生成项目即可；离线生成失败会提示检查 `module cache`，不要改为引用主仓或联网下载未发布模块。以下设置只影响当前 PowerShell 进程，不要修改用户/系统环境变量。

## 2. 创建项目（Minimal 与 Workbench）

在 `framework/winui` 目录或任意目录用 `-WinUI` 指定框架根。目标可为带空格和中文的路径；不存在时生成器在**目标同盘父目录**暂存，成功后原子落位；目标已存在时只接受空目录，绝不覆盖已有文件。

```powershell
$env:CGO_ENABLED='0'; $env:GOWORK='off'; $env:GOPROXY='off'; $env:GOTOOLCHAIN='local'
$sdk = (Get-Command go -CommandType Application | Select-Object -First 1).Source   # 或 Win7 补丁 SDK 的 go.exe
$winui = (Resolve-Path -LiteralPath '..\winui').Path   # 指向本机 WinUI 源码目录；在框架目录内可改用当前目录

# 最小模板（省略 -Template 与旧命令等价）
& "$winui\scripts\new-winui-project.ps1" -ProjectDir '..\我的 工具' -Module 'example.org/tools/minimal' -WinUI $winui -GoExe $sdk

# 工作台模板：搜索、虚拟表格、详情、主题、P35 布局与 P36 快捷键
& "$winui\scripts\new-winui-project.ps1" -ProjectDir '..\我的 工作台' -Module 'example.org/tools/workbench' -WinUI $winui -GoExe $sdk -Template Workbench
```

成功时最后一行是 `PROJECT=<完整项目目录>`。模板文件与字段见 [TEMPLATES.md](TEMPLATES.md)。Minimal 生成 `main_windows.go`、`go.mod`、`go.sum`；Workbench 另生成 `workbench.go` 与 `items.go`，全部只用公开 `gfx`/`host`/`widget`、标准库与合成数据，不访问真实日志/网络/剪贴板。

生成器会把 `go.sum` 复制到新项目并写入本地 replace：目标与 WinUI 在同盘时写相对路径（如 `../winui`；按目标位置计算）；跨盘无法相对定位时保留旧的绝对本地路径兼容方式，迁移后执行 `go mod edit "-replace=github.com/soldors/winui=<新路径>"` 再 `go mod tidy`。生成器不修改用户配置或现有文件。

## 3. 构建、启动与隔离自检

生成后在项目目录执行。自动验证只通过 `-smoke` 的 `host.RunChecks` 隔离私有桌面，不会弹交互窗口或读取真实数据；直接运行不带 `-smoke` 的 exe 才是给用户交互使用。

```powershell
$proj = '..\我的 工作台'
Push-Location -LiteralPath $proj
try {
    $env:GOWORK='off'; $env:GOPROXY='off'; $env:CGO_ENABLED='0'; $env:GOTOOLCHAIN='local'; $env:GOOS='windows'
    foreach ($arch in 'amd64','386') {
        $env:GOARCH = $arch
        & $sdk build -mod=readonly -o "workbench-$arch.exe" .
        if ($LASTEXITCODE) { throw "build $arch failed" }
        & ".\workbench-$arch.exe" -smoke
        if ($LASTEXITCODE) { throw "smoke $arch failed" }
    }
} finally { Pop-Location }
```

- Minimal 模板的 `-smoke` 退出码 0 即通过；Workbench 模板成功会额外打印 `WORKBENCH_SMOKE_PASS`。失败退出非零并输出原因。
- 交互启动：在项目目录运行 `.\workbench-amd64.exe`（或 386 产物）。Workbench 支持搜索过滤（`Enter`/按钮）、`↑/↓/Home/End/PageUp/PageDown` 选择、`Ctrl+F` 聚焦搜索、`Ctrl+T` 浅/深主题、`Ctrl+R` 重置、鼠标选择与滚轮，以及拖动列表/详情分隔条；Minimal 为输入、回车/按钮应用与状态文本。
- 运行框架自带示例和自动化时同样只用隔离入口：例如 `go run -mod=readonly ./examples/layout -smoke`、`go run -mod=readonly ./examples/gallery -smoke`（不要为自动化测试加 `-smoke` 以外的交互启动）；完整框架验证使用 `.\scripts\test-winui.ps1`。

## 4. Win7 与双架构验证

```powershell
# 补丁工具链（生成、构建、测试/自检均使用同一个补丁 go.exe）
$win7 = $env:WIN7_GO_EXE   # 预先指向 XTLS/go-win7 补丁 SDK 的 go.exe
& "$winui\scripts\new-winui-project.ps1" -ProjectDir '..\Win7 工作台' -Module 'example.org/tools/win7workbench' -WinUI $winui -GoExe $win7 -Template Workbench
# 在项目目录：用 $win7 对 amd64/386 构建并运行 -smoke；框架门禁：
Push-Location -LiteralPath $winui
try {
    .\scripts\test-winui.ps1 -Win7 -GoExe $win7
} finally { Pop-Location }
```

Win7 补丁 SDK 的编译/自动化通过**不等于**真实 Windows 7 SP1 实机验证；真实机器上的字体回退、IME、真实剪贴板/文件选窗、DPI 迁移仍需交互会话按 [RELEASE.md](RELEASE.md) 复核。自动化测试在隔离私有桌面执行，不切换桌面、不操作真实剪贴板或用户桌面窗口。

## 5. 常见错误与处理

| 现象 / 错误 | 原因与处理 |
| --- | --- |
| `Invalid application module name.` / `Invalid application module.` | `-Module` 需为 `example.org/team/app` 这类合法 Go 模块路径；不要用 `../invalid`、空格、`..` 段或 `github.com/soldors/winui`。 |
| `Project destination must be empty.` / 非空目标 | 目标已存在且含文件，生成器不覆盖；换全新项目目录，保留原文件自行迁移。目标可以是空目录或不存在路径。 |
| `Choose a project directory outside WinUI.` / `Cannot resolve reparse point safely` | 项目不能放在框架目录或其下级，也不能经 junction/符号链接绕回源目录；符号链接目标不安全时直接拒绝。 |
| `Offline setup failed. Check SDK and populate the module cache from WinUI/go.sum.` | 离线缓存缺少 `golang.org/x/sys` 或模块缓存不一致；在联网构建机准备同版本缓存，确认 `-GoExe` 是 Go 1.26.0+ 且 `GOPROXY=off`、`GOWORK=off`。 |
| `Destination appeared while generating project.` / `Destination changed...` | 生成期间目标被其他进程创建/写入，生成器不会覆盖并已清理本次暂存；重新选择新目录生成。 |
| 构建报 `replacement directory ... does not exist` | 移动项目或框架后本地 replace 失效；把 `-replace` 改为新的相对路径（或跨盘兼容绝对路径）后 `go mod tidy`。 |
| Win7 目标无法启动或 `Not a valid Win32 application` | 确认使用 `-GoExe` 补丁 SDK 构建对应架构；普通 Go 工具链构建的 exe 不能替代 Win7 兼容构建。 |
| 框架门禁/UI 测试报隔离失败 | 不要绕过 `host.RunChecks` 或切换桌面；按错误检查当前会话权限/Job 支持，保留日志后在有桌面会话环境重跑。 |

## 6. 进阶文档与发布边界

- 按场景查 API 用法：[COMPONENTS.md](COMPONENTS.md)；完整声明：[REFERENCE.md](REFERENCE.md)；API 指南：[API.md](API.md)。
- 布局、表格、无障碍、大文本、多窗口、局部重绘与资源压测：[LAYOUT.md](LAYOUT.md)、[TABLE_WORKFLOW.md](TABLE_WORKFLOW.md)、[ACCESSIBILITY.md](ACCESSIBILITY.md)、[LARGE_TEXT.md](LARGE_TEXT.md)、[WINDOW_STATE.md](WINDOW_STATE.md)、[REPAINT.md](REPAINT.md)、[RESOURCE_STRESS.md](RESOURCE_STRESS.md)。
- AI Agent 任务提示词与工程约束：[AGENT_GUIDE.md](AGENT_GUIDE.md)。
- 本地打包/候选与兼容性：[RELEASE.md](RELEASE.md)、[COMPATIBILITY.md](COMPATIBILITY.md)。
- 当前**未创建远端、未打标签、未发布、未确认公开许可**；不要在文档或脚本中写公网 `go get`/下载步骤，不要提交本机绝对路径、公司数据或构建产物。集成与发布由项目所有者统一决定。
