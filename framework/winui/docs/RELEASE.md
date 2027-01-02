# 本地打包与复用验收

本目录为未发布的独立 Go 模块。打包仅在本地生成源码候选及 SHA256 校验文件。脚本不创建标签、不上传远程、不更改应用版本。源码包不包含 Go SDK 和外部模块缓存。

## 修改接口后

在 Windows 模块目录下用 Go 1.26.0 或更新版本执行。先查看导出变更，确认兼容性，更新 API 指南、示例与变更记录，再生成快照并评审差异。

~~~powershell
$env:CGO_ENABLED = '0'
$env:GOWORK = 'off'
go test -count=1 -run '^TestPublicReference$' ./uitest -args -write-public-reference
git diff -- docs/REFERENCE.md
.\scripts\test-winui.ps1
.\scripts\test-winui.ps1 -Win7 -GoExe $env:WIN7_GO_EXE
~~~

脚本同时测试 amd64 和 386，检查实际依赖、vet、构建和必跑用例。外部消费测试在空目录另建模块，复制各示例的生产源码，通过 replace 引用本地框架，关闭代理并执行独立桌面自检。跨项目测试不依赖父项目。

## 兼容性和独立消费

保留上一版经评审的 REFERENCE.md，再从模块根目录运行以下命令。基线是显式文件，解压后的检查无需 Git 历史。

~~~powershell
.\scripts\check-winui-api.ps1 -Baseline ..\previous\docs\REFERENCE.md
~~~

检查按包、接收类型和名字对照声明，忽略注释、换行和文件移动。新增项会列出，删除、签名或类型变化、结构体字段变化返回失败。新增字段也可能影响无键字面量。声明对比不推断行为、隐式接口满足或全部 Go 兼容性。仍须运行外部消费测试。hello 校验深色 PNG 的实际像素（320×128、CardSurface/Accent/Success），其余 monitor、controls、gallery、accessibility、textviewer、workspace、layout 通过隔离桌面 `-smoke`。新增或遗漏示例必须在 `scripts/p31-candidate.ps1` 显式登记，否则候选检查失败。模板也会在独立项目中运行。

## 生成本地候选

使用干净的 Git 检出，输出目录放到模块外。把示例 SDK 位置改为已安装的 XTLS/go-win7 路径。先备好两套工具链和 go.sum 对应的模块缓存。

~~~powershell
.\scripts\package-winui.ps1 -OutDir (Join-Path $env:TEMP ([guid]::NewGuid().ToString())) -Win7GoExe $env:WIN7_GO_EXE
~~~

脚本从 HEAD 中只归档当前模块。在输出目录下的独立 .check 子目录解压并离线运行两套门禁。全部成功后输出 zip、同名 .sha256、源提交号和验收目录。已存在的候选不会被覆盖。接收方核对 SHA256 后解压，在自己的项目中按 [接入说明](../README.md#接入其他项目) 使用本地 replace。解压副本可直接测试，无需 Git。重新从提交打包时需要 Git 检出。

## P31 本地候选演练入口（v0.1.0-rc.1，未正式发布）

新增 `scripts/p31-candidate.ps1`，串联 P24 兼容性检测、源码归档、摘要校验后干净解压、现代 SDK 与 Win7 SDK 双工具链检查、模板生成与消费，以及 7 个示例的双架构自动化入口。仅允许显式 `vMAJOR.MINOR.PATCH-rc.N` 候选号，报告始终标记 `formal_release = false`。不创建标签、签名、远端、上传、推送或正式发布。

~~~powershell
$baseline = (Resolve-Path .\framework\winui\uitest\testdata\REFERENCE-ffb7e66c.md).Path
$sdk = $env:WIN7_GO_EXE  # 指向已安装的 XTLS/go-win7 go.exe
$dest = Join-Path $env:TEMP ("WinUI 候选 " + [guid]::NewGuid().ToString('N'))
Push-Location framework/winui
try {
    # 快速校验：版本格式、基线摘要、公开声明差异。验证已有包时同时传 -Archive 和 -ExpectedSHA256
    .\scripts\p31-candidate.ps1 -Mode Validate -Version 'v0.1.0-rc.1' -Baseline $baseline
    if ($LASTEXITCODE) { throw 'P31 validate failed' }
    # 完整演练：以上 + 干净归档 + 双工具链 + 离线独立模板消费 + 示例双架构
    .\scripts\p31-candidate.ps1 -Mode Full -Version 'v0.1.0-rc.1' -Baseline $baseline -OutDir $dest -Win7GoExe $sdk
    if ($LASTEXITCODE) { throw 'P31 full drill failed' }
} finally { Pop-Location }
~~~

- 输出目录必须位于模块外、全新且为空；脏模块、重复输出、源目录内输出会被拒绝。
- 失败保留 `p31-steps.log`、`p31-failure.json` 与失败摘要，不删除也不覆盖已有候选包。
- 成功输出 `p31-candidate.json`（机器可读报告：版本、源提交、模块树、两套 Go 版本、amd64/386、基线摘要、ZIP 与 SHA256、各步骤结论）、`p31-manifest.txt`（简明清单）、`p31-steps.log`、ZIP 与 `.sha256`。
- 归档安全扫描禁止 `.git`、主仓目录、凭据/密钥、日志、缓存、图片、构建产物、绝对开发路径以及未跟踪文件；仅在摘要核对通过后解压可信候选。
- 回归入口：`go test -v -count=1 -run '^TestP31' ./uitest`（11 个 `TestP31*` 与 9 个归档安全子用例，覆盖正常校验、版本非法、基线与签名差异、摘要不匹配、损坏包、输出冲突、失败不覆盖旧候选、脏模块拒绝）。

兼容性策略与最小旧消费方编译验证见 [兼容性说明](COMPATIBILITY.md)。候选只包含报告中 `module_tree` 所标识的 WinUI 模块。评审合并后应从干净检出重新生成，核实 `source_commit` 等于已验收的 HEAD。指定额外的 `-ReportPath` 时须选择模块及输出目录之外的新文件。

## 独立仓库准备清单

1. 确认公开模块地址、版本号语义和许可文件；当前仓库尚未为独立框架指定公开分发许可，属于未决项，本轮仅检查状态、不添加许可。
2. 确认代码签名与校验和分发渠道；本轮不签名、不上传、不打标签。
3. 确认 Go 1.26.0+ 与 XTLS/go-win7 补丁 SDK 的获取方式；源码包不含 SDK 与 `golang.org/x/sys` 模块缓存。
4. 将 `p31-candidate.json`、`p31-manifest.txt`、ZIP 与 `.sha256` 作为交接证据，接收方先核对 SHA256 再解压。
5. 在消费方独立项目中以本地 `replace` 指向解压模块；未来切远端时移除 `replace` 并重跑兼容性比较与离线消费验证。

## 实机复核矩阵

Win7 补丁 SDK 门禁通过**不等于**真实 Win7 实测；下表须在交互会话分别记录，不得混写。

| 平台 | 工具链 | 必验项 | 当前状态 |
| --- | --- | --- | --- |
| 真实 Windows 7 SP1 | XTLS/go-win7 补丁 Go 1.26.1 | 启动、字体回退、中文/IME、原生子窗口与焦点、100%/125%/150% DPI、GDI/USER 回收 | 待实机执行（本轮仅完成 Win7 SDK 双架构门禁） |
| 现代 Windows 10/11 | 官方 Go 1.26.1 | 双窗口拖动跨 DPI、弹窗遮罩与焦点恢复、系统文件选窗取消/覆盖/Unicode 路径、RDP 剪贴板延迟 | 待实机执行（本轮完成隔离桌面自动化与双架构构建） |

自动化只允许隔离桌面自检；不得在正常测试中启动前台 GUI、访问真实剪贴板、数据库、主机凭据或工作区，不改 `TEMP`/`TMP`/`LOCALAPPDATA`。

## 回退步骤

1. 停止使用当前候选，按 `p31-manifest.txt` 中的 `SHA256` 与 ZIP 实际哈希比对，确认保留的是可信旧候选。
2. 消费方将 `replace` 指回已核验的旧解压目录或旧提交归档，执行 `go mod tidy -diff`、`go build -mod=readonly ./...` 与 `-smoke`；若回退涉及公开声明变化，先用 `check-winui-api.ps1` 复验。
3. 需要重新生成时，使用全新空输出目录，不覆盖旧候选；失败诊断单独留在失败目录。
4. 任何候选都未发布远端，因此无需远端回滚；若已由集成人合入，回退commit并保留 `HANDOFF.md` 与 `p31-candidate.json` 供追溯。

- 在真实 Win7 SP1 和现代 Windows 上分别验证启动、字体回退、原生子窗。双工具链构建与当前机器的执行不能代替旧系统实测。
- 在不同 DPI 的实体显示器间拖动两个窗口及所属弹窗，检查缩放、输入法候选位置、选择和关闭后焦点。
- 使用交互会话验证系统文件选窗的取消、覆盖确认、Unicode 路径和 RDP 剪贴板延迟。不要在普通测试中访问系统剪贴板。
- 如需对外分发，先由项目所有者确认许可、模块地址、签名与版本。当前仓库没有为独立框架指定公开分发许可。

## P40 RC2 本地候选演练（v0.1.0-rc.2，未正式发布）

在 P31 机制上补齐 P35–P37 后的发行验收。所有演练 `formal_release` 为布尔 `false`，不创建标签、签名、远端或上传；禁止把补丁工具链测试当作真实 Win7 实机验证。`-Mode Full` 与 `-Mode Validate` 的原参数、报告键和 rc.1 行为保持不变。

~~~powershell
$baseline = (Resolve-Path .\uitest\testdata\REFERENCE-ffb7e66c.md).Path
$dest = Join-Path $env:TEMP ("WinUI RC2 " + [guid]::NewGuid().ToString('N'))
.\scripts\p31-candidate.ps1 -Mode Full -Version 'v0.1.0-rc.2' -Baseline $baseline -OutDir $dest -GoExe $modern -Win7GoExe $win7
if ($LASTEXITCODE) { throw 'RC2 candidate drill failed' }
~~~

`-Mode Full` 从可信解压包运行全部命令，记录每步真实命令、工具链、架构与耗时：

- `api_baseline` 解析冻结基线 `637 -> 796 declarations, 159 changes`，仅允许 `ADDED`；报告同时记录冻结基线与当前 `docs/REFERENCE.md` 的 SHA256。
- `archive_source`/`verify_digest`/`trusted_unpack` 与 `archive_source_matches`：从提交 `module_tree` 归档，先校验摘要再解压，逐文件以 Git blob 身份核对归档与提交源码一致，只含唯一 `winui/` 根。
- `toolchain_modern`、`toolchain_win7`：各自在解压包上跑框架全量门禁（amd64/386），分别记录 `go_version`、`goroot`、`patched_sdk` 与 `framework_gate`；Win7 SDK 必须含 `isLegacyWin7ConsoleHandle`。
- 模板：`template_generate`、`template_amd64`、`template_386` 为最小模板的真实离线生成、依赖闭包与 `-smoke`；`template.workbench.status` 来自生成器有效 `-Template` 参数探测，支持时自动增加 `template_workbench_generate`、`template_workbench_amd64`、`template_workbench_386`，不支持时记 `not_supported_by_baseline_generator`，不声称通过。
- 示例：`example_matrix.<arch>.<name>` 保留兼容键；`example_matrix_by_toolchain.<sdk>.<arch>.<name>` 与 `example_runs.<sdk>.<arch>.<name>` 记录两套 SDK × 双架构 × 8 个示例的真实运行与参数；hello 的 PNG 证据包含像素与 SHA256。
- `readiness`（`winui.readiness.v1`）严格区分本地自动检查、实机证据与公开发行；`public_release_allowed` 恒为 `false`。

只读审核入口用于独立复核（不启动完整构建，不发布任何产物）：

~~~powershell
.\scripts\p31-candidate.ps1 -Mode Audit -Audit Matrix -Version 'v0.1.0-rc.2' -CandidateDir $dest -ModuleDir .
.\scripts\p31-candidate.ps1 -Mode Audit -Audit Provenance -Version 'v0.1.0-rc.2' -CandidateDir $dest -ModuleDir . -Baseline $baseline -BaselineSHA256 'C40893D68BF7D05C57123E6D4D891E8A7A3EA2C6D671BC9C50A8579D85DD156B'
.\scripts\p31-candidate.ps1 -Mode Audit -Audit Readiness -Version 'v0.1.0-rc.2' -CandidateDir $dest -ModuleDir . -EvidencePath <证据.json>
.\scripts\p31-candidate.ps1 -Mode Audit -Audit Layout -Version 'v0.1.0-rc.2' -ModuleDir . -OutDir <新的空目录>
~~~

`package-winui.ps1` 同时在独立 Git 仓根目录与嵌套 `framework/winui` 两种布局下解析真实模块树、校验归档与源一致，成功后才输出 `REVISION=`/`SOURCE=`/`SHA256=`/`VERIFIED_TREE=`；`-Archive`/`-ExpectedSHA256` 保持原 `SHA256 MATCH` 校验。

失败保护：子进程失败、坏归档、脏模块、非空输出目录都只写 `p31-steps.log` 与 `p31-failure.json`（仅在全新输出目录），绝不覆盖已有候选或写成功标记。**发行前检查清单、13 项实机矩阵与所有者待决事项见 [RC2_CHECKLIST.md](RC2_CHECKLIST.md)**。