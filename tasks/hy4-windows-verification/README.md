# HY4 Windows 回归门禁与构建验收 · 交接

本目录交付一套**可复跑**的 Windows 回归门禁与构建验收工具，替代 `artifacts/core-sql-import-reliability/ui/` 下写死工作树路径的一次性 `run-ui-all-partitioned.js` / `check-ui-hangs.js`。同一入口可在**任意两个独立工作树**上运行、逐用例对账，并产出可追溯的双架构构建证据。

- 不修改产品代码、现有 UI 用例断言、其他 Agent 分支或真实用户数据。
- 构建仍以 `scripts/build.ps1` 为唯一编译入口；本工具只做验收与对账。
- 桌面挂起用例独占运行、隔离数据目录、按精确 PID 清理**本脚本启动的进程树**，不碰用户或其他 Agent 的进程。

## 文件

| 文件 | 职责 |
| --- | --- |
| `scripts/verify-windows.ps1` | 主入口：参数校验、HEAD 校验、环境指纹、档位编排、对账、报告 |
| `scripts/verify/lib.ps1` | 公共库：进程运行器、超时隔离、go test -json 分类、对账、internal/vet |
| `scripts/verify/build-acceptance.ps1` | M3：复用 build.ps1 + 双架构 PE/长度/SHA256/smoke 证据 |
| `scripts/verify/selftest.ps1` | 工具自身回归（确定性夹具，11 个场景） |
| `scripts/verify/args-regression.ps1` | launcher 参数保真回归：原生 argv 回环 + stdout/stderr/真实退出码（42 项断言） |
| `scripts/verify/fixtures/args-echo/` | 原生参数回显夹具：JSON argv、stderr 标记、`--exit-code` 真实退出码 |
| `scripts/verify/fixtures/fake-go.ps1` | 夹具：模拟 go test -json 的 pass/fail/hang/partial/no-match/infra |
| `scripts/verify/gate-regression.ps1` | 入口级回归：通过 `verify-windows.ps1` 正常入口覆盖联审假通过场景（6 个） |
| `scripts/verify/fixtures/gate-repo/` | 临时 git 夹具模板：非零退出、清单编译失败、构建失败、跳过桌面、SHA 校验 |

## 环境

- Go 1.26.1（go.mod 要求 1.26），CGO 关闭；Windows 11 专业版，PowerShell 5.1/7 均可。
- 子进程使用 .NET `Process` 采集真实退出码（PowerShell 5.1 的 `Start-Process -PassThru` 在隐藏重定向下会返回空 `ExitCode`）。stdout/stderr 落盘，超时只按精确 PID 清理本脚本启动的进程树，并校验根进程确实消失。根进程是 job launcher：它先在执行任何用户代码之前把自身加入父进程创建的命名 kill-on-close Job Object，再启动目标；绑定失败即中止启动。根进程提前退出时仍以同一墙钟排空输出，并以 job 的 `ActiveProcesses=0` 作为 `CleanupDone=true` 的必要条件。
- 脚本内解析 Go 真实 GOCACHE/GOPATH，隔离 `LocalAppData`/`APPDATA` 时不会触发全量重编译。
- 安装路径、用户目录、分支名全部由参数或当前仓库解析，无硬编码绝对路径。

## 快速档命令

两个工作树（候选与基线）必须各自 HEAD 匹配预期 SHA，否则以退出码 2 拒绝。

```powershell
pwsh -NoProfile -File scripts/verify-windows.ps1 `
  -Tree . `
  -CandidateSha f47561e0859496d959a83ebae748309044d149aa `
  -BaselineTree D:/Codes/DevOpsTool/.cache/hy4-windows-verification/baseline `
  -OutputDir artifacts/hy4/quick -Mode quick `
  -GoTestTimeoutSec 60 -WallTimeoutSec 90 -Render gdi
```

快速档覆盖三个既有问题样本（`TestReviewSQLShowsCurrentTabAfterAddingMany`、`TestV34UIAObjectDetailLabel`、`TestV4ExpandableRowTogglesOnClickAndDoubleClick`）及一组代表性原生 UI 用例。构建是否纳入快速档由 `-IncludeBuild` 决定（见 M3）。

## 完整档命令

```powershell
pwsh -NoProfile -File scripts/verify-windows.ps1 `
  -Tree . -CandidateSha <sha> -BaselineTree <path> -BaselineSha <sha> `
  -OutputDir artifacts/hy4/full -Mode full -IncludeBuild `
  -GoTestTimeoutSec 90 -WallTimeoutSec 150
```

完整档覆盖：`cmd/opstool` 全量原生 UI、`internal/...` Core 测试、`go vet`、双架构构建验收。缺少必需阶段（full 未带 `-IncludeBuild`，或 full 使用 `-SkipDesktop`）会在 `Unverified` 字段明确标出，并在 `GateDecision.Reasons` 中记录 `missing-required-stage:*`，总门禁不返回 0。

## 构建验收（单独运行）

```powershell
pwsh -NoProfile -File scripts/verify/build-acceptance.ps1 `
  -Tree . -CandidateSha <sha> -OutputDir artifacts/hy4/build -GoExe go
```

Win7 条件（需 XTLS/go-win7 SDK，`-GoExeWin7` 指向对应补丁级别的 go.exe）：

```powershell
pwsh -NoProfile -File scripts/verify/build-acceptance.ps1 `
  -Tree . -CandidateSha <sha> -OutputDir artifacts/hy4/build-win7 `
  -Win7 -GoExeWin7 'C:\SDK\go-win7\bin\go.exe'
```

构建、冒烟与目标机手测分别记录。**未实际访问目标机并完成测试，不宣告 Win7 实机通过。**

## 工具自检

```powershell
pwsh -NoProfile -File scripts/verify/selftest.ps1 -OutputDir artifacts/hy4/selftest
```

覆盖 11 个场景：正常通过、失败、超时挂起、部分日志、无匹配、错误退出码、基础设施不可用、进程树清理、真实进程退出码采集、job 绑定失败中止、对账分组。

## 参数保真回归

```powershell
pwsh -NoProfile -File scripts/verify/args-regression.ps1 `
  -OutputDir artifacts/hy4/args-regression
```

原生夹具 `scripts/verify/fixtures/args-echo/` 按 `CommandLineToArgvW` 规则回显 argv，并写 stderr 标记、按 `--exit-code` 返回真实退出码。逐用例断言 6 组参数（无参数、空串、嵌入引号、空格、尾随反斜杠、混合）共 42 项检查：每个参数按序精确回环、stdout 只有一行 `ARGS-ECHO`、stderr 标记、真实进程退出码、job 已绑定且清理到 0 进程。launcher 必须先把自身绑定到 job，再启动目标。

## 入口级假通过回归

```powershell
pwsh -NoProfile -File scripts/verify/gate-regression.ps1 `
  -OutputDir artifacts/hy4/gate-regression
```

该脚本不直接调用 lib 私有函数，而是对临时 git 夹具调用**正常的 `verify-windows.ps1` 入口**，覆盖 12 个联审场景：

1. 逐用例 `pass` 但包级 `fail` / 进程非零退出 → 门禁必须为 1，且保留逐用例 `pass`。
2. `go test -list` 编译失败（任一侧）→ `Discovery.Ok=false`、0 次运行、门禁失败；与显式无匹配分开。
3. 显式选择无匹配 → `Discovery.Ok=true`、`Unverified=explicit-selection-no-match:*`、门禁失败。
4. `-IncludeBuild` → `Build` 非 null，`BuildExit` 写入总报告，构建脚本 marker 存在，失败原因进入 `GateDecision.Reasons`。
5. `-SkipDesktop` → `CandidateRuns/BaselineRuns` 为空、UI marker 未生成、`Unverified=native-ui-tests ...`；同场景验证短 SHA 经 Git 唯一解析。
6. 完整 SHA 存在但不是 HEAD → BAD_INPUT（2），不做前缀匹配。
7. 仅基线存在的失败用例：候选/基线分别发现清单；基线执行 `TestNativeOnlyInBaseline` 并报告 `fail`、`BaselineOnly` 和 `baseline-only-failure:*`；候选侧记为 `absent`，发现但未进入快速档的用例记为 `not_selected`。
8. 启用桌面阶段的 quick 若选择 0 个用例 → `quick-selection-empty`，门禁失败，不产生空跑通过。
9. 显式请求的名称若两侧均不存在 → `explicit-selection-not-present:both:*`；即使其他请求用例通过，门禁也必须失败。
10. 根进程提前退出但子进程仍持有重定向管道 → 总墙钟覆盖输出排空与进程树清理；子进程被 job object 清理并确认 `ActiveProcesses=0` 后，才报告 `CleanupDone=true`，同时 `TimedOut/DrainTimedOut` 进入门禁原因。
11. 根进程立即退出、子进程不持有输出管道 → 输出排空正常结束，但 `CleanupDone=true` 仍要求 job 为空且子进程已退出；门禁可通过，但清理证据必须完整。
12. job 绑定失败（launcher 无法打开命名 job）→ 启动在用户代码前中止，返回非零、`CleanupDone=false`/`binding-failed`，诊断进入块报告，门禁失败。

夹具由 `scripts/verify/fixtures/gate-repo/` 在输出目录下复制并 `git init/commit` 生成；不修改产品树、不提交临时变体。结果见 `gate-regression-report.json`。

## 退出码

| 码 | 含义 |
| --- | --- |
| 0 (PASS) | 所有受检用例通过，且分块/阶段退出状态已确认 |
| 1 (FAIL) | 存在 fail / hang / interrupted / infra / not_run；或包级失败、分块非零退出、退出状态不可确认、进程树清理失败、清单发现失败、构建冒烟异常、full 缺阶段、仅基线存在的失败用例 |
| 2 (BAD_INPUT) | HEAD 与预期 SHA 不符、目录缺失、参数非法、短 SHA 不唯一 |
| 3 (CANDIDATE) | 检出候选独有失败或对账结果不完整 |
| 4 (INFRA) | 工具链/基础设施不可用 |

## 报告结构（`report.json`）

- `Candidate` / `Baseline`：`Head`、`Tree`、`Env`（Go 版本、GOARCH/GOOS、OS、PowerShell、CPU、Session、Render、Desktop 状态、采集时间）。
- `Selection`：档位、是否显式选择、候选/基线各自的测试清单（并给出并集）。
- `Discovery`：候选与基线分别执行 `go test -list`；`Ok`、`ExitCode`、`Listed` 分侧记录，任一侧编译失败直接终止门禁。
- `Inventory`：`CandidateOnlyExists` / `BaselineOnlyExists` / `Common`（尽一侧存在）、`CandidateNotSelected` / `BaselineNotSelected`（存在但未进入本次选择）。
- `CandidateRuns` / `BaselineRuns`：每个分块的 PID、退出码及来源、退出是否确认、清理是否完成（`CleanupDone` / `CleanupScope` / `ActiveProcessesAfter`）、包级失败、超时（`TimedOut` / `DrainTimedOut`）、基础设施错误、日志路径。
- `CandidateStatus` / `BaselineStatus`：逐用例状态，取值为 `pass` / `fail` / `skip` / `hang` / `interrupted` / `infra` / `not_run` / `not_selected` / `absent`；逐用例状态如实保留，不被阶段失败改写。
- `Discovery`：`go test -list` 是否成功、退出码、列出的用例数；编译失败直接终止门禁。
- `Reconcile`：`CommonFailures`、`CommonHangs`、`CommonOtherBad`、`CandidateOnly`、`BaselineOnly`、`NotRun`、`Unstable`。`Unstable` 仅在实际复跑且状态变化时写入。
- `CoreInternal` / `Vet` / `Build`：完整档或 `-IncludeBuild` 的阶段结果；`Build` 含 `BuildExit`、manifest 路径、双架构产物和 smoke 退出码。
- `Rerun`：候选侧异常的首次状态、复跑状态与复跑日志。
- `SkipDesktop` / `Unverified`：跳过桌面、显式无匹配、缺阶段等未验范围。
- `GateDecision`：`Pass`、最终 `ExitCode`、联合判定原因；总门禁绝不只看逐用例状态。

状态语义严格区分：**未开始(not_run)**、**运行中断(interrupted)**、**失败(fail)**、**基础设施不可用(infra)**、**跳过(skip)**、超时挂起(hang)，不会统一归为通过。原始 `go test -json` 日志按分块保留，可直接审查。

SHA 参数支持完整 40 位或短 SHA；短 SHA 先由 `git rev-parse --verify <sha>^{commit}` 唯一解析，解析失败/歧义即 BAD_INPUT，HEAD 必须与解析出的完整 SHA 精确相等，不做前缀比较。

候选独有失败证明使用 `[System.IO.File]::Open(..., CreateNew, Write, None)` 独占创建临时 sentinel；若同名文件已存在，保留原始字节并拒绝运行（BAD_INPUT），`proof.json` 写入失败一律返回 FAIL。

## 桌面挂起与对账

- 原生 UI 用例独占进程运行，数据目录隔离到 `<OutputDir>/<side>/isolated-data`，GOCACHE/GOPATH 保持本机真值。
- 超过墙钟超时只 kill 本进程启动的 PID 树（`taskkill /PID <pid> /T /F`），保留日志与可取得的堆栈；其余分块继续。
- 超时块可继续细分定位（组合块内单测试未出终态时二分）。
- 两侧使用同一选择器、同一超时、同一环境；复跑保留首次异常，`Unstable` 组标识前后不一致的用例。
- 桌面锁定/无 shell 时 `Env.Desktop.State` 标记 `headless` / `no-shell`，并在 `Unverified` 标出未验范围，其余可跑门禁继续执行。

## 三条线如何复用（Core / GLM / DeepSeek）

三条线各自在自己的独立工作树运行同一入口，互不干扰：

```powershell
# Core 线
pwsh -NoProfile -File scripts/verify-windows.ps1 -Tree <core-worktree> `
  -CandidateSha <core-sha> -BaselineTree <core-baseline> -OutputDir artifacts/hy4/core ...
# GLM 线
... -Tree <glm-worktree> -CandidateSha <glm-sha> -BaselineTree <glm-baseline> ...
# DeepSeek 线
... -Tree <deepseek-worktree> -CandidateSha <deepseek-sha> -BaselineTree <deepseek-baseline> ...
```

每条线用 `-CandidateSha` 锁定自己的 HEAD，工具会拒绝 HEAD 不符的输入；`OutputDir` 分开即可保证证据不串线。

## 未验证范围

见本报告末节与各里程碑提交记录。Win7 实机、目标机手测、真实 IME/剪贴板/RDP/读屏等非本工具可判定的项目，必须在实际环境另行记录。
