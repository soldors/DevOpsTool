# WinUI AI Agent 开发指南

本指南让 Agent 只凭框架目录和业务需求即可创建、修改、验证新的 Windows 桌面项目；也约定维护框架本身时的规则。第 3、4 节提供可直接使用的可复制任务提示词。先读 [AGENTS.md](../AGENTS.md)、[COMPONENTS.md](COMPONENTS.md)、[TEMPLATES.md](TEMPLATES.md) 与 [QUICKSTART.md](QUICKSTART.md)。

## 1. 角色边界

### 业务消费项目（新工具/新模块）

- 只通过本地 `replace` 引用 WinUI 目录；业务项目只导入 `github.com/soldors/winui/gfx`、`host`、`widget` 和自有包/标准库，禁止导入 `internal/win32`、`uitest`、OpsTool 业务层、第三方 GUI/Windows 封装或本机绝对路径。
- 不修改框架目录、不复制框架源码进业务项目、不把业务数据/公司密钥/真实日志写入模板或测试；需要扩展控件时优先在业务视图用公开 API 组合；确实缺失的公共能力应作为框架变更单独提交并补兼容性、示例和独立消费测试。
- 新项目优先用 `scripts/new-winui-project.ps1` 生成：
  - 小工具/最小起点：`-Template Minimal`（省略默认）。
  - 带搜索、虚拟表格、详情、主题与键盘操作的工作台：`-Template Workbench`。
  - 仅在生成后的独立项目里写业务代码；不直接引用框架自带 `examples/` 作为业务依赖。
- 业务项目决定本地状态、数据源、错误文本、权限和生命周期；框架提供窗口、绘图、控件和输入基础设施。公开 API 范围见 [REFERENCE](REFERENCE.md)，场景用法见 [COMPONENTS](COMPONENTS.md)。

### 框架维护

- 保持五包分层：`widget` → `host` → `gfx` → `internal/win32`，`uitest` 仅供测试；生产包不能反向依赖更高层、示例或业务。无新增外部依赖（仅标准库 + `golang.org/x/sys/windows`）；`CGO_ENABLED=0`、`GOWORK=off`、`GOTOOLCHAIN=local`、Windows amd64/386、Win7 补丁工具链兼容。
- 公开 API/行为变化先核对 `docs/REFERENCE.md` 与冻结基线与兼容性策略（[COMPATIBILITY.md](COMPATIBILITY.md)），同步示例、文档、模板、测试与 [`CHANGELOG.md`](../CHANGELOG.md)；不随便改 `go.mod`/`go.sum`、冻结基线、已有公共 API 或验收阈值。
- 运行框架门禁：从 `framework/winui` 执行 `.\scripts\test-winui.ps1`；Win7 用 `.\scripts\test-winui.ps1 -Win7 -GoExe <补丁 go.exe>`。界面/桌面测试必须经 `host.RunChecks` 隔离私有桌面；不显示交互窗口、不切桌面、不操作真实剪贴板/文件选窗/用户配置。
- 新增自绘控件/浮层/原生子窗必须保持焦点、IME、裁剪、关闭还焦、Tab/方向键导航、资源释放和无障碍树契约；更新模板时保持 P24 默认模板文件契约与 P39 模板用例通过。

## 2. 必须遵守的工程约束

1. **线程亲和**：`host.Run` 回调、`Draw`、`Activate`、`Key`、`Drag`、`Wheel`、`CloseView` 均在 UI 线程；`Frame`、DC、字体、光栅、HWND、控件状态只在 UI 线程访问。后台只做数据工作，通过 `Window.Post` 投递到所属窗口，用 `Window.Done` 等待关闭；不持 `Frame`，不在后台调用 `Invalidate`/`SetTheme`。
2. **稳定标识**：控件用非零且同帧唯一的 `host.WidgetID`/`CommandID`；列表/表格/树/选区用稳定非零业务键（`RowKey`/`Column.Key`/节点主键），不用屏幕行号或数组序号。重复行用 `PushID`/`PopID` 或 `HashID` 作用域；菜单项命令非零且唯一；按下/释放必须同 ID/命令。
3. **焦点与输入法**：每个输入框长期持有独立 `host.Edit`，每帧传同一指针与正确 `TextFieldIn` 视口；不复制预编辑文本到 `Value`，不写回明文密码；平台 IME 优先于 Esc/Enter/Tab；离屏/滚动/模态时不丢草稿或抢焦点；`Window.MoveFocus`/快捷键遵循 P36 作用域与冲突检测，Tab/方向键不被自绘控件吞掉。
4. **状态与代次**：异步/重活必须可取消并核对代次（源版本、查询/页码、窗口存活）；过期结果与已关闭窗口的投递丢弃；进度投递不阻塞（`Post` 返回 false 时合并/丢弃），最终状态可重试但监听 `Done`；不把后台结果直接写视图。
5. **只读与隐私**：默认只读数据源，除非业务明确要求写操作并使用系统原生/安全确认；不记录日志正文、搜索关键词、密码、令牌、剪贴板或敏感完整路径到调试输出、文件、设置或测试夹具；不把真实日志/用户配置当示例；导出/复制前明确范围、权限、临时文件清理与源文件保护；测试只用合成数据和临时目录。
6. **布局与 DPI**：所有逻辑尺寸按 96 DPI 定义，经 `Frame.Px` 换算一次；布局用 `widget.Arranger`/`Layout`/`Split` 的物理矩形同时用于绘制、命中、原生子窗和裁剪，不二次缩放；在 96/144/192 DPI、浅/深主题、窄窗/正常窗与窗口缩放后检查文本不重叠、关键操作可达、焦点可见。
7. **视觉与资源**：只用主题语义色（`Theme.*`/`Layers.*`），不写裸 RGB/十六进制颜色；字重仅 400/700；字体用 `FontSet` 角色；绘图只在窗口资源上执行，创建者释放 `Surface`/`Image`/`Font`/`IconCache`/`Raster`，不跨窗口共享可变图形缓存。动画由 `WakeAt` 驱动，不启动无主 goroutine。句柄预热后同状态 30 轮 GDI/USER 净增长必须 ≤0，不用强制 GC/裁剪工作集掩盖泄漏。
8. **隔离与双架构**：所有创建窗口的自动化测试和 `-smoke` 在 `host.RunChecks` 隔离桌面执行；不启动交互前台的正常测试、不操作真实剪贴板/文件选窗/系统设置。使用当前检查的 Go 工具链与 `GOARCH`（amd64/386）构建/运行；Win7 交付另用 Win7 补丁 SDK 验证并注明“工具链门禁通过≠真实 Win7 实机验证”。不在 Go 测试里递归跑整套框架门禁。
9. **健壮性与可测试性**：模板/项目必须能离线构建（`GOWORK=off`、`GOPROXY=off`、`CGO_ENABLED=0`）；`-smoke` 用断言并在失败时非零退出；关键逻辑拆成纯函数便于单测；临时/生成目录先预检、同盘暂存、成功再发布，失败清理只限本次创建对象，不覆盖用户文件。

## 3. 可直接复制的业务任务提示词

将下面占位符替换为实际路径和需求后发给 Agent。业务 Agent 不需要访问 OpsTool 主仓。

```text
你负责在 Windows 上使用 WinUI 框架开发一个新的纯 Go 桌面工具。
框架目录（只读）：{框架目录}
业务需求：{目标用户、核心场景、输入数据来源、关键操作与输出、验收标准}
项目目录（新目录）：{项目目录}
模块名：{module，例如 example.org/tools/my-tool}
模板：{Minimal 或 Workbench}

约束：
1. 先阅读框架目录的 AGENTS.md、README.md、docs/QUICKSTART.md、docs/COMPONENTS.md、docs/TEMPLATES.md、docs/AGENT_GUIDE.md；按需查阅 docs/API.md、docs/REFERENCE.md 和对应 docs/*.md。
2. 只运行框架 scripts/new-winui-project.ps1 生成项目；除了生成出的临时消费项目，不修改框架目录中的任何文件。只依赖标准库、自有包和公开 gfx/host/widget，不导入 internal/win32、uitest、OpsTool 或第三方依赖；若确需新的公共能力，先在交付报告中提出，不要私改框架。
3. 先定义合成数据和可单测的纯状态逻辑，再实现 Draw/Activate/Key/Drag/Wheel。窗口状态放在视图；任何后台工作必须可取消、核对代次并经 Window.Post 回 UI；关闭窗口释放自有资源。只使用主题语义色、96 DPI 逻辑尺寸和公开控件；保持浅/深主题、96/144/192 DPI 与窄窗口可用。
4. 实现有断言的 -smoke（host.RunChecks 隔离桌面、合成数据、临时目录）；增加 httptest/纯单元测试（若适用）。不能访问真实网络/数据库/日志/剪贴板/系统设置，不能弹交互文件选窗。
5. 离线环境执行（CGO_ENABLED=0, GOWORK=off, GOTOOLCHAIN=local, GOPROXY=off）：
   go build -mod=readonly ./...
   go vet -mod=readonly ./...
   go test -mod=readonly -count=1 ./...
   构建并运行 amd64/386 的 -smoke（Win7 目标再用补丁 SDK 构建/验证）。
6. 最终交付：改动文件清单、运行/构建命令与退出码、测试与 smoke 结果、已覆盖状态/交互、未覆盖项与风险。不要合并/推送/发布，不要改用户环境或本机绝对路径配置。
```

## 4. 框架维护任务提示词

```text
你负责维护 WinUI 框架（目录：{框架目录}）。
变更目标：{具体问题或功能}
边界：不新增外部依赖，不改 go.mod/go.sum、冻结基线、已有公开 API 兼容性或无关任务；保持五包单向分层（widget -> host -> gfx -> internal/win32；uitest 仅测试）和纯 Go/Windows amd64+386、Win7 补丁工具链兼容。
要求：
1. 先读框架 AGENTS.md、README.md、docs/COMPONENTS.md、docs/AGENT_GUIDE.md 与相关专题文档；核对已有公开语义和测试。
2. 修改生产代码时同步必要文档、示例、模板（如行为影响模板）、CHANGELOG 与独立消费测试；新增公开能力先确认 API 兼容性与 REFERENCE 快照影响，不手改 REFERENCE 生成文件。
3. 补充确定性单测/隔离桌面测试（host.RunChecks、合成数据/临时目录、禁止真实剪贴板/桌面）；回归资源/句柄门禁和 96–192 DPI 浅深主题。
4. 依次执行定向测试、.\scripts\test-winui.ps1、Win7 补丁 SDK 门禁（.\scripts\test-winui.ps1 -Win7 -GoExe <补丁工具链>）；若改生成器/模板，另验证默认 Minimal 契约与 Workbench 生成、编译、隔离 smoke、双架构与离线消费。
5. 汇报：提交/文件范围、API 与行为变化、真实命令与退出码、双架构/双工具链结果、未覆盖项（区分工具链、隔离桌面与实机）。不合并/推送/建远端/打标签/改版本或正式发布。
```

## 5. 常见失败排查

- **`Invalid application module name` / `Invalid application module.`**：模块名须匹配 `host/domain` 形式，只用 ASCII 字母数字 `_ . -` 与 `/` 段，不用 `..`、空格或保留的 WinUI 模块名。
- **`Project destination must be empty.` / 目标已存在且被占用**：换一个全新的目录；若旧目录内有需保留文件，生成器不会覆盖或清理它。不要用空目录以外的目标。
- **离线 `module cache` 错误**：先在能联网的构建机执行框架目录 `go mod download` 或复制已有模块缓存（含 `golang.org/x/sys` 与 `github.com/soldors/winui`）；离线机器使用同一 Go 版本与 `GOPATH/pkg/mod` 缓存，再执行生成。
- **`Choose a project directory outside WinUI.`**：项目不能生成在框架目录内部或与框架重叠；经 junction/symlink 绕回源目录同样会被拒绝。
- **Windows 路径/编码**：生成器与构建命令应使用 `-LiteralPath`/`-ProjectDir` 明确传参；PowerShell 5.1 与 7 均受支持；在脚本中检查外部命令 `$LASTEXITCODE`。不要设置全局环境变量或修改用户 TEMP/TMP/LOCALAPPDATA。
- **Win7 构建失败**：确认使用 XTLS/go-win7 补丁 SDK（`-GoExe` 指向其 `go.exe`）；普通官方 Go 构建的 exe 不代表 Win7 兼容；工具链门禁通过也不等于真实 Win7 实机测试。
