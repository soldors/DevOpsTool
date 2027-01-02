# WinUI 项目模板

WinUI 目前随本地源码分发（未发布到公开模块代理），项目通过本地 `replace` 引用本目录。生成器 `scripts/new-winui-project.ps1` 提供两种可运行模板：

| `-Template` | 定位 | 输出文件 |
| --- | --- | --- |
| `Minimal`（默认，省略参数即此值） | 最小输入→应用→状态窗口，适合脚本/小工具或作为自定义业务起点 | `go.mod`、`go.sum`、`main_windows.go` |
| `Workbench` | 可直接改造的业务工作台：搜索框、可键盘操作的虚拟表格、详情、主题切换、状态栏、Toast、P35 `Arranger` 布局与 P36 快捷键/焦点 | `go.mod`、`go.sum`、`main_windows.go`、`workbench.go`、`items.go` |

模板只依赖标准库和公开 `gfx`/`host`/`widget`；使用纯合成数据，不访问真实日志、网络、剪贴板或外部业务系统。模板文件位于 `templates/main_windows.go.tmpl` 与 `templates/workbench/*.tmpl`。

## 1. 创建命令

在 `framework/winui` 目录执行（也可在任意当前目录用 `-WinUI` 指向框架根）：

```powershell
$env:CGO_ENABLED='0'; $env:GOWORK='off'; $env:GOPROXY='off'; $env:GOTOOLCHAIN='local'
# 最简模板（默认，与原命令完全兼容）
.\scripts\new-winui-project.ps1 -ProjectDir '..\我的 工具' -Module example.org/tools/minimal -WinUI .
# 工作台模板（含空格、中文路径同样可用）
.\scripts\new-winui-project.ps1 -ProjectDir '..\我的 工作台' -Module example.org/tools/workbench -WinUI . -Template Workbench
```

完整参数：

| 参数 | 必填 | 说明 |
| --- | --- | --- |
| `-ProjectDir` | 是 | 目标项目目录。不存在时在**同盘父目录**暂存完成后原子落位；已存在时只允许为**空目录**（空目录内交付文件，不覆盖既有文件）；非空目录、文件、重解析点/符号链接、源目录及其下级、与源目录重叠的路径均拒绝。含空格和中文的路径受支持。 |
| `-Module` | 是 | Go 模块名，如 `example.org/team/app`；拒绝空值、非法字符、`.`/`..` 段、`github.com/soldors/winui` 及 `../` 等。 |
| `-WinUI` | 否 | 本地 WinUI 模块目录，默认 `scripts` 的父目录。必须包含 `go.mod`、`go.sum`、`templates/`。 |
| `-GoExe` | 否 | 用于 `go mod init/edit/tidy` 的 Go 可执行文件，默认 PATH 的 `go`。Win7 构建时指向补丁 SDK；生成后构建也使用同一 SDK。 |
| `-Template` | 否 | `Minimal`（默认，省略与显式 `-Template Minimal` 等价）或 `Workbench`。 |

生成成功只在标准输出最后打印 `PROJECT=<目录>`；失败返回非零并在错误中说明原因（无效模块、目标非空/改变、离线模块缓存缺失等）。生成器只在进程内临时设置 `GOWORK=off`、`GOTOOLCHAIN=local`、`GOPROXY=off`、`CGO_ENABLED=0`，结束恢复用户环境；不修改用户/系统 Go 配置、不联网、不改已有文件。

## 2. 依赖与 `replace` 规则

- 生成器把 `go.sum` 复制到新项目并在离线环境执行 `go mod tidy`，依赖只能来自本机模块缓存（至少包含 `github.com/soldors/winui` 与间接 `golang.org/x/sys`）。缓存缺失时生成失败且不会发布半成品；可在联网构建机预先执行 `go mod download` 填充缓存，或复制已有模块缓存。
- 当目标目录与 WinUI 在同一磁盘卷时，`go.mod` 写入**相对路径的本地 replace**（如 `replace github.com/soldors/winui => ../winui`），不写机器绝对目录，可随目录移动一起保留；相对路径按目标 `go.mod` 所在目录计算。
- 目标与 WinUI 跨磁盘时无法用相对路径，继续使用原生成器的兼容方式（绝对本地路径 replace）；迁移后执行 `go mod edit "-replace=github.com/soldors/winui=<新路径>"` 再 `go mod tidy`。当前没有公开版本/远端，因此不要写公网下载命令或按版本远程拉取模块。
- Win7 目标机器构建使用 `-GoExe <XTLS/go-win7 go.exe>` 生成并构建；补丁工具链门禁通过不等同真实 Win7 实机验证。

## 3. Minimal 模板

字段与文件（原 P24 契约）：`go.mod`、`go.sum`、`main_windows.go`。`main_windows.go` 保持原有输入框、回车提交、按钮与状态文本；`-smoke` 使用 `host.RunChecks(30s, check)` 在隔离桌面打开真实窗口，检查 `Snapshot`、原生 Edit 可用性并提交“示例”，失败非零。

```powershell
Push-Location -LiteralPath '..\我的 工具'
try {
    foreach ($arch in 'amd64','386') {
        $env:GOARCH=$arch
        go build -mod=readonly -o "tool-$arch.exe" .
        if ($LASTEXITCODE) { throw 'build failed' }
        .\tool-amd64.exe -smoke   # 或按当前架构 smoke；自动化入口以 host.RunChecks 隔离
    }
} finally { Pop-Location }
```

运行 `tool-amd64.exe` 可直接交互；不传 `-smoke` 时不进入 `RunChecks`。原 `TestP24NewProject` 与 P31 候选消费继续使用默认模板。

## 4. Workbench 模板

`Workbench` 生成一个可直接运行、也可按业务替换数据的独立工具：

| 文件 | 内容 / 修改入口 |
| --- | --- |
| `main_windows.go` | `main`、`-smoke` 标志、`host.RunChecks(30s, ...)` 与 `WORKBENCH_SMOKE_PASS` 输出 |
| `workbench.go` | `workbenchView`、`Draw`/`Activate`/`Key`/`Drag`/`Wheel`/`CanClose`、快捷键注册、`-smoke` 断言 |
| `items.go` | 合成 `workItem` 列表、`workRows`（`TableRows`，以稳定非零 ID 为 `RowKey`）与筛选函数 |

### 界面与行为

- **布局（P35）**：根 `widget.Arranger.Column` 分为工具栏/主体/状态栏；工具栏 `Arranger.Row`；主体 `Arranger.SplitPane` 与 `widget.Split` 分隔列表和详情；详情 `Arranger.Column`。所有 `Padding`/`Gap`/`CellSpec` 为 96 DPI 逻辑值，返回物理矩形复用；窄窗（<310 逻辑像素列表区）自动切换紧凑列集合，窗口缩小/放大每帧重新计算，无固定绝对坐标。
- **搜索（原生 Edit）**：工具栏 `widget.TextField` 绑定长期 `host.Edit`（占位词、`Submit` 回车应用、`Navigate` 让方向键可到视图）；`搜索`/`Enter` 按标题、负责人、状态、优先级和说明做大小写不敏感筛选；`清空` 清空输入并恢复全部；无匹配时详情显示 `widget.EmptyState`。
- **列表/表格**：`widget.Table` 行源 `workRows` 使用合成工单 ID 作为稳定 `RowKey`；列 `编号/标题/负责人/状态`，状态列通过 `PaintCell` 使用主题语义色（`Warning`/`Success`/`AccentText`），不写裸 RGB。单击行（`Table.Row`）或用键盘选择更新详情。
- **键盘操作**：`↑/↓/Home/End/PageUp/PageDown` 在可见结果中移动选择并自动保持选中行在表视口内（`table.Visible`/`table.Offset`）；`Tab/Shift+Tab` 由宿主按当帧可聚焦控件移动；`Enter`/`Space` 激活聚焦行或按钮；`Esc` 由宿主/视图按优先级处理。列表数据与筛选只操作内存合成数据。
- **P36 焦点与快捷键**：`shortcutBindings()` 注册窗口作用域快捷键：`Ctrl+F` 聚焦搜索框（`Edit.RequestFocus` 并在 `Draw` 用 `Frame.FocusedEditID` 核验焦点）、`Ctrl+T` 切换浅/深主题（`Window.SetTheme(gfx.DefaultTheme(...))`）、`Ctrl+R` 重置筛选与选择。快捷键通过 `Window.DispatchShortcut`/真实按键分发；冲突返回 `*host.ShortcutConflictError`（模板注册失败会关窗返回错误）。`-smoke` 还验证 `Window.MoveFocus(host.FocusNext)` 能推进焦点。
- **详情与状态反馈**：右侧面板显示编号、状态、负责人、优先级、标题和换行说明；底部 `widget.StatusBar` 显示当前显示/总条数和操作提示；`widget.Feedback` 提供按钮 Tooltip 与操作 Toast；空结果使用 `EmptyState`。
- **窗口缩放与关闭**：无后台 goroutine、无定时器、无文件/网络资源。`CanClose` 清理临时视图标志并允许关闭；关闭窗口由宿主销毁字体、位图、原生 Edit 与命中资源。`-smoke` 在 `host.RunChecks` 隔离桌面打开真实窗口，依次验证初始快照、筛选 `付款` 得到 2 条、方向键选择变化、`Ctrl+T` 主题、`Ctrl+F` 搜索框焦点、`MoveFocus`、`Ctrl+R` 重置、CanClose；全部通过才打印 `WORKBENCH_SMOKE_PASS`，否则非零退出。

### 运行与验证

```powershell
$env:CGO_ENABLED='0'; $env:GOWORK='off'; $env:GOTOOLCHAIN='local'; $env:GOPROXY='off'
Push-Location -LiteralPath '..\我的 工作台'
try {
    foreach ($arch in 'amd64','386') {
        $env:GOARCH=$arch
        go build -mod=readonly -o "workbench-$arch.exe" .
        if ($LASTEXITCODE) { throw 'build failed' }
        & ".\workbench-$arch.exe" -smoke   # 仅隔离桌面自检；输出 WORKBENCH_SMOKE_PASS
        if ($LASTEXITCODE) { throw 'smoke failed' }
    }
} finally { Pop-Location }
```

直接运行生成的 exe 可交互体验；自动化只执行 `-smoke`（内部 `host.RunChecks` 创建私有桌面，不弹用户桌面、不读真实数据）。若要改为业务工具：在 `items.go` 替换合成记录与只读数据源，在 `workbench.go` 扩展列/详情/命令/状态，保持 `Draw` 只记录、`Activate`/`Key`/`Drag`/`Wheel` 改状态、后台仅 `Window.Post`、公开包导入白名单与合成测试数据。

## 5. 安全发布与错误处理

- **暂存与发布**：生成器先在目标同盘父目录建立唯一 `.winui-<GUID>` 暂存，全部模板复制、`go mod init/edit/tidy` 完成后再发布；目标不存在时原子移动暂存目录；目标原本是空目录时逐文件移动，绝不覆盖已有文件，并在失败时只回滚本次移动的文件/创建的目录，保留原空目录或用户后来放入的文件。
- **预检拒绝**：非法模块名、非空目标、既有文件、重新解析点/符号链接目标、源目录自身/下级或与源目录重叠、缺少模板/文件、离线模块缓存缺失均失败且不留下半成品。目标在生成期间出现或变化时拒绝发布并清理本次暂存；未知目录不会被递归清理。
- **失败处理**：保留完整错误输出（含离线缓存提示），不发布失败项目；含空格/中文路径使用 PowerShell 参数数组和原生命令检查退出码。若生成时目标已存在且非空，先关闭占用文件或换新目录；若提示模块缓存缺失，先在联网构建机准备 `golang.org/x/sys` 与本地 WinUI 依赖缓存再离线执行；若跨盘提示后续迁移，按上节更新相对 replace。
- **未公开发布**：模板与框架均未发布到远端；不创建远端、不打标签、不写版本或签名。许可、发布地址、版本策略由项目所有者另行确认。

## 6. 回归与验收入口

从 `framework/winui` 运行（完整脚本自动覆盖现代 SDK 与 Win7 补丁 SDK 的 amd64/386）：

```powershell
.\scripts\test-winui.ps1
.\scripts\test-winui.ps1 -Win7 -GoExe <XTLS/go-win7 go.exe>
```

自动用例：`TestP39Documentation`、`TestP39TemplateDefault`、`TestP39TemplateWorkbench`、`TestP39TemplateSafety`、`TestP39TemplateOffline` 以及保留的 `TestP24NewProject`；均位于 `uitest/p39_*_windows_test.go` 与既有 P24 测试。生成器的验收不得依赖主仓工作区或公网；测试用临时目录、合成数据与 `host.RunChecks` 隔离桌面，不修改全局 Go 设置。
