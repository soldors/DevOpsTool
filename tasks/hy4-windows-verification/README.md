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
| `scripts/verify/selftest.ps1` | 工具自身回归（确定性夹具，9 个场景） |
| `scripts/verify/fixtures/fake-go.ps1` | 夹具：模拟 go test -json 的 pass/fail/hang/partial/no-match/infra |

## 环境

- Go 1.26.1（go.mod 要求 1.26），CGO 关闭；Windows 11 专业版，PowerShell 5.1/7 均可。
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

完整档覆盖：`cmd/opstool` 全量原生 UI、`internal/...` Core 测试、`go vet`、双架构构建验收。缺少任一阶段（例如 full 未带 `-IncludeBuild`）会在报告 `Unverified` 字段明确标出。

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

覆盖 9 个场景：正常通过、失败、超时挂起、部分日志、无匹配、错误退出码、基础设施不可用、进程树清理、对账分组。

## 退出码

| 码 | 含义 |
| --- | --- |
| 0 (PASS) | 所有受检用例通过 |
| 1 (FAIL) | 存在 fail / hang / interrupted / infra / not_run 或构建冒烟异常 |
| 2 (BAD_INPUT) | HEAD 与预期 SHA 不符、目录缺失、参数非法 |
| 3 (CANDIDATE) | 检出候选独有失败或对账结果不完整 |

## 报告结构（`report.json`）

- `Candidate` / `Baseline`：`Head`、`Tree`、`Env`（Go 版本、GOARCH/GOOS、OS、PowerShell、CPU、Session、Render、Desktop 状态、采集时间）。
- `Selection`：档位、是否显式选择、测试清单。
- `CandidateRuns` / `BaselineRuns`：每个分块的 PID、退出码、是否超时、是否基础设施错误、日志路径。
- `CandidateStatus` / `BaselineStatus`：逐用例状态，取值为 `pass` / `fail` / `skip` / `hang` / `interrupted` / `infra` / `not_run`。
- `Reconcile`：`CommonFailures`、`CommonHangs`、`CommonOtherBad`、`CandidateOnly`、`BaselineOnly`、`NotRun`、`Unstable`。
- `CoreInternal` / `Vet` / `Build`：完整档的阶段结果。
- `Unverified`：未验范围与缺项。

状态语义严格区分：**未开始(not_run)**、**运行中断(interrupted)**、**失败(fail)**、**基础设施不可用(infra)**、**跳过(skip)**、超时挂起(hang)，不会统一归为通过。原始 `go test -json` 日志按分块保留，可直接审查。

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
