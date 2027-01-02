# WinUI 独立仓库与历史导出

本文说明 P38 的本地导出工具、自动验收脚本、历史重建规则、隐私边界和失败恢复。所有操作只读源仓 Git 对象并写入一个全新的输出目录；不创建远程、不打标签、不发布、不修改源仓历史或工作树。

## 1. 交付工具与验收入口

| 文件 | 职责 |
| --- | --- |
| `scripts/export-winui-history.ps1` | 从当前工作树所在的源仓读取一个完整提交，重建 `WinUI` 独立仓库、提取 `WinUILogViewer`、写出 `history.json` |
| `scripts/test-winui-history.ps1` | 合成仓库快测、真实导出、树/历史/离线消费校验；Quick 与 Full 双模式 |
| `docs/WINUI_HISTORY.md` | 本说明 |

两个脚本只依赖本机 PowerShell 7+、Git for Windows 和 Go SDK（完整模式需要常规 SDK 与 Win7 补丁 SDK）；不调用网络、任务包入口或其他安装工具。

### 导出命令

在任务源的根工作树运行（也可从其他目录运行；脚本按自身目录定位源仓）：

```powershell
pwsh -NoProfile -File .\scripts\export-winui-history.ps1 `
  -Revision <源仓的本地完整 40 位提交号> -OutDir <不存在的新目录>
```

成功时只在 `OutDir` 下生成 `WinUI`、`WinUILogViewer`、`history.json` 三项，并在标准输出打印一行：

```text
P38_EXPORT_OK revision=<源提交> main=<新仓 main> tree=<模块树> commits=<有效提交数> out=<路径>
```

`-OutDir` 必须不存在，父目录必须已存在；脚本不会创建或覆盖已有目标。`-Revision` 必须是本地完整 40 位十六进制提交对象，拒绝缩写、未知对象、树对象以及缺少 `framework/winui` 或 `examples/loganalyzer` 的提交。

### 自动验收命令

统一任务包入口会调用以下脚本（本脚本不递归调用任务包入口）：

```powershell
pwsh -NoProfile -File .\scripts\test-winui-history.ps1 `
  -Revision <完整提交号> -OutDir <新目录> `
  -GoExe <常规 go.exe> -Win7GoExe <Win7 补丁 go.exe> [-Quick]
```

- **Quick**：只做快速合成仓库测试，不创建参数 `OutDir`，成功后单独打印 `P38_HISTORY_PASS quick`。
- **Full**：先跑同一套快速测试，再直接在参数 `OutDir` 生成导出物，验证源/目标树、独立对象库、`fsck --full --strict`、分支/远端/标签、源仓不变、`WinUILogViewer` 公共导入与双工具链离线消费、重新克隆后离线可用；更新 `history.json` 的外部消费结果后单独打印 `P38_HISTORY_PASS full`。
- 失败返回非零并保留已创建的临时测试工作区；成功自动清理自己创建的临时目录。

## 2. 独立 WinUI 仓库

输出 `WinUI/` 是真正独立的本地 Git 仓库：

- 默认且唯一分支 `main`，`HEAD` 位于 `main`；无远端、无标签、无 alternate/外部对象库、无 worktree 关联、无拷贝 hooks。
- `HEAD^{tree}` 严格等于源提交的 `framework/winui` 子树树 ID；根模块名为 `github.com/soldors/winui`，`go.mod`/`go.sum`/全部源码、示例、脚本与源模块逐字节一致（Git 树对象直接复用）。
- 对象库只包含所选历史树的 blob/tree、重建后的新 commit 对象与新仓库自己的索引；不包含源仓 `.git`、其他业务文件、日志、凭据或与 WinUI 无关的历史对象。
- 工作树由新仓 `git reset --hard`（`core.autocrlf=false`）填充；保留 blob 字节、CRLF/LF 行尾和 Git 树/索引中的执行位（Windows 文件系统上的执行位语义受平台限制，但 Git mode 保持一致）。
- 使用 `git init --template=<空目录>` 创建仓库，不安装模板 hooks；不设置用户级 Git 配置或钩子。

## 3. 历史重建规则与映射

导出脚本以 `git rev-list --topo-order --reverse --parents <Revision>` 遍历源提交祖先，并用 `git cat-file --batch-check` 查询每个提交的 `framework/winui` 子树；不存在时回退到旧阶段 `internal/winui` 子树。

对每个拥有所选子树的提交，按拓扑顺序映射父提交并按以下规则处理：

1. **路径阶段**：优先 `framework/winui`（独立模块阶段）；仅当它不存在时使用 `internal/winui`（旧框架阶段）。旧阶段只保留可识别的有效历史，不虚构独立 Go 模块或声称其可构建。
2. **子树不变**：若所选树与唯一映射父提交的树相同，提交被跳过，原因记为 `unchanged_subtree`。仅修改根仓业务文件、测试驱动文件或其他无关路径的源提交不会进入新仓。
3. **父关系简约**：合并映射后的父子关系去重；若某个映射父提交已经是另一个映射父提交的祖先，则删除冗余父边。
4. **冗余合并折叠**：合并提交经父关系简约后只剩一个父提交，且树与父树相同，则跳过，原因记为 `redundant_merge`。这折叠了仅合并已包含历史、内容无变化的冗余合并。
5. **有效合并保留**：仍有两个及以上独立父历史的合并提交保留为双亲/多亲提交，即使其树等于某一个父树，因为它汇集了独立分支历史。
6. **元数据**：保留源提交的完整消息字节、树、父顺序、作者名/邮箱/时间、提交者名/邮箱/时间；不复制 GPG 签名或附加头。由于树、父关系、元数据与消息均确定，同一源提交重复导出会得到相同的新提交对象和 `main`。
7. **旧根**：第一个保留的旧阶段提交成为新仓根提交；迁移提交（`internal/winui` → `framework/winui`）保留为正常内容变更，新仓历史从旧阶段自然延续到模块阶段。

`history.json` 的 `export.mapping` 记录每个保留的源提交到新提交的完整 40 位映射（含树、阶段、父子、主题、作者/提交者信息和消息摘要）；`export.skipped` 记录因不变或冗余合并跳过的拥有所选子树的源提交及映射到的保留提交；`skipped_by_reason` 给出计数。`source_ancestors_without_winui_tree` 统计未触及所选路径的无关祖先提交。这样既可审计每个源提交，又不会把大量无关根仓历史写入新仓。

## 4. WinUILogViewer 提取

`WinUILogViewer/` 是同一源提交 `examples/loganalyzer` 的纯文件副本（不是 Git 仓库），与 `WinUI/` 并列：

- 文件逐字节从源提交的 blob 复制，保留原目录结构和可执行模式（在支持的平台上）；源示例本身不被修改。
- 仅对以下三个文件做路径同步，并写入 `history.json` 的 `rewrites`（源/目标、原因、修改前后 SHA-256、替换计数）：
  1. `go.mod`：`replace github.com/soldors/winui => ../../framework/winui` 改为 `=> ../WinUI`。
  2. `p37_imports_test.go`：同样改写 replace 期望；把原 `examples/loganalyzer` 目录归属校验改为“当前目录名为 `WinUILogViewer` 且并列 `../WinUI/go.mod` 存在”，保留全部生产导入白名单、禁止私有/Win32/xcgui/OpsTool/绝对路径、无 `go.work`、`x/sys` 间接依赖和文件名小写检查，不削弱断言。
  3. `README.md`：同步 `WinUILogViewer`、`../WinUI` 等运行说明与路径，避免指向源仓嵌套路径。
- 其他文件若仍含源仓相对路径引用，导出器直接报错而不是静默保留错误说明。
- 完整验收在 `WinUILogViewer` 目录以 `GOWORK=off`、`GOPROXY=off`、`CGO_ENABLED=0` 运行 `go list -mod=readonly -m` 核对模块目录确实解析到并列 `WinUI`，并用常规 SDK 与 Win7 补丁 SDK 分别执行副本 `scripts/test-loganalyzer.ps1 -GoExe <sdk>`，核查 amd64/386 测试、构建和 `P37_SMOKE_PASS`（每个工具链至少两个架构标记与公共导入/隔离 UI 测试通过）。
- 另把 `WinUI` 重新 `git clone --no-local --no-hardlinks` 到临时目录、删除克隆的 origin 远端并复制 `WinUILogViewer` 到克隆旁，断网环境变量下再次运行消费者脚本并核对模块解析到克隆而不是原导出目录；结果写入 `history.json.external_consumption.clone_offline`。

## 5. 安全落位、失败证据与重复导出

- **目标校验**：解析 `OutDir` 的父目录重解析点，拒绝已存在目标（含悬空链接）、源仓内部、与源仓重叠（目标包含源或源包含目标）、经重解析点回到源仓的路径。`OutDir` 目标不存在时只在其物理父目录创建本次唯一 `.p38-winui-history-stage-<token>` 暂存目录。
- **暂存归属**：暂存目录写入 `.p38-export-owner.json`（token、目标、修订）；成功发布前重新核对目标仍不存在、父路径未变、暂存仍受父目录约束，再把暂存目录原子移动为 `OutDir`。目标出现竞争时不会覆盖。
- **失败回收**：任何失败只回收本次暂存目录，且必须核对父目录、目录名前缀和 owner token；未知目录或目标永不被递归清理。失败以 JSON 记录到标准错误（字段包括 `status:"failed"`、`error`、`requested_out`、`stage_created`、`stage_cleaned`、`stage_remaining`、`source_repository_changed`、`evidence`），由调用方日志留存；目标不会出现半成品。
- **导出内部核对**：发布前执行 HEAD 树与源 `framework/winui` 树相等、工作树干净、仅 `main` 分支、无远端/标签、无 alternates、`.git` 为独立目录、`git fsck --full --strict`、源仓工作树/HEAD/分支状态不变等检查；`history.json` 初始 `external_consumption.status` 为 `pending_full_test_script`，完整测试脚本成功后才改为 `pass` 并补充结果。
- **重复导出**：相同源提交到两个新目录应得到相同新仓 `main`、相同映射和 `WinUILogViewer` 内容；导出器不写入当前时间、随机数或输出绝对路径到导出内容（工作文件路径除外），`history.json` 在 Full 前逐字节一致。Quick 合成仓测试同时导出两次并比较提交、树和 `history.json` 摘要。

## 6. 隐私审查与公开发布边界

历史重建故意保留源提交元数据，因此**公开前必须重新审查**：

- 保留内容包括作者/提交者的显示名、邮箱、原始时间戳，完整提交消息（可能包含分支名、内部工单/轮次编号、协作流程、Agent 名称或内部路径），以及源提交 ID。`history.json.privacy.authors_preserved` 列出实际出现的作者身份，`publication_review_required=true`、`license_status=undetermined`。
- 独立仓库当前没有项目方确认的公开许可证、签名或远端发布地址。本轮禁止创建远端、推送、打标签、签名、写版本号或正式发布；集成方须在项目所有者决定许可、公开作者信息范围和模块地址后另行处理。
- 不把源仓 `.git` 配置、凭据、hooks、工作树链接或业务数据复制到新仓；新仓不含日志、用户数据、内部业务文件或构建产物。导出工具自身使用的临时对象/消息文件在成功或安全清理时移除。
- 合成快测使用虚构身份 `P38 Synthetic <p38-synthetic@example.invalid>`；真实导出保留的是所选源提交的真实元数据。

## 7. 验证层次与已知边界

- **自动化历史/仓库验证**：Quick 合成仓库覆盖旧 `internal/winui` → `framework/winui` 迁移、无关根文件、合并与冗余合并、CRLF/二进制/执行位/中文空格路径、冲突目标、源内目标、短/未知/树/缺子树修订、导出中途改写失败清理、重复导出等价、源示例不变；Full 在真实提交上重复静态、树、对象库、离线消费者和源不变检查。
- **消费者验证**：在隔离桌面由 `host.RunChecks` 执行 `WinUILogViewer` 的 `P37_SMOKE_PASS` 自检；测试使用合成数据与临时目录，不读取真实日志、不操作真实剪贴板。`WinUILogViewer` 仍只导入标准库、自身包和 `gfx`/`host`/`widget`。
- **框架门禁**：任务包统一入口在本脚本成功后在导出的 `WinUI` 内分别以常规 SDK 与 Win7 补丁 SDK 运行 `scripts/test-winui.ps1`（amd64/386 双架构）。本脚本不重复该门禁，也不递归调用任务包入口。
- **Win7 边界**：双工具链通过只表示按 Win7 补丁工具链编译并运行自动化测试/隔离桌面检查，不等于在真实 Windows 7 SP1 机器上人工实测；实机验证由发布前流程另行完成。导出/历史/克隆校验不需要 GUI，运行在普通 PowerShell 进程。
- **已知边界**：只导出 `framework/winui` 子树与 `examples/loganalyzer` 单示例；`framework/winui` 自带的其他示例仍在 WinUI 树内。旧阶段提交只保留子树历史且不可独立构建。GPG 签名/额外 commit headers 不保留；目标同卷暂存移动，跨卷 `OutDir` 通过“源仓只读导出到目标暂存目录”的流式 pack 路径支持。未修改源仓历史、未改框架/API/测试阈值、未创建任何远端。
