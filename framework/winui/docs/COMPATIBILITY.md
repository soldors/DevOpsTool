# P31 公开接口兼容性说明

本文档对应 P31 `v0.1.0-rc.1` 与 P40 `v0.1.0-rc.2` 本地候选演练（**均未正式发布**）。比较基准是本轮开始前冻结的公开声明，不自动接受或重写基线。

## 冻结基线

| 项目 | 值 |
| --- | --- |
| 基线文件 | `uitest/testdata/REFERENCE-ffb7e66c.md`（与原任务包逐字节一致） |
| 原始 SHA256 | `C40893D68BF7D05C57123E6D4D891E8A7A3EA2C6D671BC9C50A8579D85DD156B` |
| 来源提交 | `ffb7e66cee3e6875550fdf047bf51fa9f9ed9819` |
| 对照命令 | `.\scripts\check-winui-api.ps1 -Baseline <baseline>` |

比较结果：`637 -> 721 declarations, 84 changes`。84 项全部为 `ADDED`，没有 `REMOVED`、`CHANGED` 或 `STRUCT` 字段变化。因此冻结基线声明的旧消费方公开调用面保持完整。

### 新增公开声明（84 项）

- `host.HoverDamageView`
- `widget.CharacterRange`、`widget.CharacterRangeTextBounded`、`widget.TextRangeWriter`、`widget.WriteCharacterRangeTo`
- `widget.TextView.CharacterRange`、`widget.TextView.CharacterSelection`、`widget.TextView.CharacterSelectionEnabled`、`widget.TextView.ClearCharacterSelection`、`widget.TextView.CurrentMatchPosition`、`widget.TextView.JumpToLine`、`widget.TextView.PointerDown`、`widget.TextView.PointerDrag`、`widget.TextView.SetCharacterSelection`、`widget.TextView.SetCharacterSelectionEnabled`、`widget.TextView.SetWrap`、`widget.TextView.WrapEnabled`

- [表格工作流](TABLE_WORKFLOW.md) 新增 67 项，涵盖列筛选、布局快照、TSV 限制、批量提交、历史记录及相关错误。所有名称及签名见 [公开声明](REFERENCE.md)。

声明比较按包、接收类型和名字规范化 Go AST，忽略注释、换行和文件移动；它不推断运行时行为、隐式接口满足或未导出状态变化。新增结构体字段（本轮无）仍可能影响旧代码中的无键字面量，消费方应尽量使用字段名初始化。

## 升级说明与行为兼容清单

1. 现有旧消费方无需改动 `gfx`、`host`、`widget` 的既有调用。字符范围、自动折行和表格工作流均可按需接入。
2. 新增的 `TextView` 选择与换行能力属于可选行为，旧调用方继续使用默认配置；不会改变既有指针拖拽、键盘焦点、绘制裁剪与资源回收约定。
3. `host.HoverDamageView` 为新增悬停局部重绘接口，旧窗口不实现它时也照常工作。
4. 依赖闭包未变化：框架仍仅依赖标准库和 `golang.org/x/sys/windows`，`GOWORK=off`、`GOPROXY=off`、`CGO_ENABLED=0`，`go.mod`/`go.sum` 未增加依赖。
5. 自动化行为回归由 `.\scripts\test-winui.ps1` 在 amd64/386 双架构覆盖，包含外部消费测试、私有桌面自检、句柄净增长与必跑用例清单。

## 最小旧消费方编译验证

验证方式：在独立、全新且含空格与中文的目录中，以冻结基线的公开调用面构造最小消费方（`gfx.DefaultTheme`、`host.Run`、`widget.Button`、`widget.TextField`），使用 `new-winui-project.ps1` 生成 `go.mod`/`go.sum`/`main_windows.go`，通过本地 `replace` 指向解压后的候选模块。

```powershell
$env:GOWORK = 'off'
$env:GOPROXY = 'off'
$env:CGO_ENABLED = '0'
$project = Join-Path $env:TEMP ("独立 消费 " + [guid]::NewGuid().ToString())
& .\scripts\new-winui-project.ps1 -ProjectDir $project `
    -Module 'example.org/legacy/consumer' -WinUI (Get-Location).Path
Push-Location $project
go build -mod=readonly -o legacy.exe .
go list -mod=readonly -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' .
.\legacy.exe -smoke
Pop-Location
```

P31 演练的 `template_generate`、`template_amd64`、`template_386` 步骤以及 `uitest` 的 `TestP24NewProject`、`TestExternal`、`TestWinUIExternalConsumer` 均按上述隔离模式复核模块路径、依赖闭包与 `replace` 的真实指向。当前验证使用本地源码分发和本地 `replace`；未建立远端版本，也未切换为远端依赖。

## 分发与依赖切换边界

- **当前**：仅源码分发（SHA256 保护的 ZIP）+ 本地 `replace` + 模板生成；接收方离线校验摘要后解压使用，不依赖主仓、父 `go.work` 或用户目录副本。
- **未来远端切换**：需先由项目所有者明确模块地址、公开许可、版本号与签名策略，再发布真实远端版本；消费方将 `replace` 移除并改为固定 `require github.com/soldors/winui vX.Y.Z`，重新执行本文件的兼容性比较与离线消费验证。
- **本次禁止项**：未创建远端仓库、未打标签、未签名、未添加许可证、未上传、未推送、未正式发布、未修改 OpsTool 版本。

## RC2（b9179547）公开声明差异

冻结基线仍为 `uitest/testdata/REFERENCE-ffb7e66c.md`，SHA256 `C40893D68BF7D05C57123E6D4D891E8A7A3EA2C6D671BC9C50A8579D85DD156B`（来源提交 `ffb7e66cee3e6875550fdf047bf51fa9f9ed9819`）。**禁止用当前快照替换历史基线**；当前 `docs/REFERENCE.md`（796 项声明）由任务包单独校验，不替代冻结基线。

`.\scripts\check-winui-api.ps1 -Baseline .\uitest\testdata\REFERENCE-ffb7e66c.md` 的结果为 `637 -> 796 declarations, 159 changes`：159 项全部 `ADDED`，`REMOVED=0`、`CHANGED=0`、`STRUCT=0`。新增声明涵盖 P32–P37 的布局（`widget.Arranger`、`CellSpec`、`Padding`）、表格筛选/布局/批量编辑/历史、有界日志与文本选择/折行、高对比度、焦点导航、作用域快捷键与会话事件、只读 UIA 子树与表格 Grid/GridItem 等；完整名称与签名见 [公开声明](REFERENCE.md)，历史 rc.1 的 84 项差异仍保留在上文记录中。

由于没有删除、签名变化或结构体字段变化，冻结基线声明的旧消费方公开调用面保持完整；旧代码无需修改即可调用既有 `gfx`、`host`、`widget` 入口。新增能力均为按需接入，默认不改变既有行为。声明比较仍按包、接收类型和名字规范化 Go AST，不推断运行时行为、隐式接口满足或未导出状态变化，因此仍须运行 `test-winui.ps1`、双工具链门禁与独立消费测试。

依赖闭包未变化：生产包仅导入标准库与 `golang.org/x/sys/windows`，`GOWORK=off`、`GOPROXY=off`、`CGO_ENABLED=0`，`go.mod`/`go.sum` 未增加依赖。P37 是独立外部消费项目，不纳入框架 ZIP；集成人需用最终候选包在独立仓库复验。发行前实机与所有者决策见 [RC2_CHECKLIST.md](RC2_CHECKLIST.md)。