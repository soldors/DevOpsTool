# HY4 Windows 回归门禁与构建验收 · 最终交接

## 里程碑提交

| 里程碑 | 提交 | 摘要 |
| --- | --- | --- |
| M1 | `af9e854b2db3c09fb7ff89b8f7a44bbd61d6df07` | 参数化入口、HEAD 校验、环境指纹、双工作树基线对账 |
| M2 | `75efebacd7bdef6e747c2902fca198c46fd52299` | 挂起隔离、精确进程树清理、确定性夹具与 9 场景自检、对账分组 |
| M3 | `30cb8abd827c467a67b9b93c86ff525423cf0e4f` | 双架构构建验收、PE/SHA256/smoke 证据清单 |
| M4 | `c7a73a9aca06e3dfe8c13c921477bd3a67cdecdb` | 可复跑验收、候选独有失败证明、最终交接 |
| M5（联审修复） | `9f4c0595ddf03baaa040b9a834133ad85d4c0027` | 假通过路径修复、入口级回归、SHA/证明安全 |
| M6（联审收口） | `905cceda951ee3ade704856f89692a0f55a540e5` | 真实退出码采集、双侧测试清单、Win7 构建路径 |
| M7（三项收口） | `1fc1f01761e732f6badd69b866773bdb0d1149b2` | 空选择/显式缺失失败、job 清理与输出排空、共同 main 验收 |
| M8（Job 绑定时间窗） | `a5b716815a0a7786ecb451c8025e15006e6ec991` | launcher 先绑定后执行、绑定失败中止、loose child 清理回归 |

最终分支：`codex/hy4-windows-verification`，仅本地提交，待联审后合并。修复证据提交在 M5 之后追加，只增加 `evidence/final-fix/`，不改动被测脚本。

## 交付物

- `scripts/verify-windows.ps1`：主入口（工作树/SHA/基线/输出/档位/有限超时）。
- `scripts/verify/lib.ps1`：运行器、状态分类、对账、internal/vet、环境指纹。
- `scripts/verify/build-acceptance.ps1`：复用 `scripts/build.ps1` 的双架构产物验收。
- `scripts/verify/selftest.ps1` + `scripts/verify/fixtures/fake-go.ps1`：工具自身回归（9/9）。
- `scripts/verify/candidate-only-proof.ps1`：候选独有失败检出证明（临时变体，自动清理）。
- `tasks/hy4-windows-verification/README.md`：可复制的快速/完整命令、退出码、报告结构、未验范围、三线复用。
- `tasks/hy4-windows-verification/M1.md`、`M2.md`、`M3.md`：各阶段实测记录。
- `tasks/hy4-windows-verification/evidence/`：真实测试报告、原始 go test -json 日志、构建清单。

## 基线与环境

- 基线 SHA：`f47561e0859496d959a83ebae748309044d149aa`（HEAD 校验通过）。
- 两个独立工作树：`worktree`（候选）与 `baseline-worktree`（detached 基线）。
- 实测环境：Go 1.26.1 windows/amd64，Windows 11 专业版，PowerShell 5.1，Session=Console，Desktop=available，20 核。

## 真实测试报告

### 快速档双工作树基线（evidence/m1）

- 15 个代表性用例（含三个既有问题样本），两侧均 **13 pass / 1 fail / 1 skip**。
- 三个问题样本本机实测：`TestReviewSQLShowsCurrentTabAfterAddingMany` pass、`TestV4ExpandableRowTogglesOnClickAndDoubleClick` pass、`TestV34UIAObjectDetailLabel` fail（`ui_v34_shell_a11y_windows_test.go:108`，UIA 只读标记缺失）。按本机实测，未照抄旧失败数量。
- 对账：`CommonFailures=[TestV34UIAObjectDetailLabel]`，候选独有/基线独有/未运行均为空；退出码 1（存在失败，符合预期）。

### 工具自检（evidence/m2）

9/9 场景通过：正常通过、失败、超时挂起、部分日志、无匹配、错误退出码、基础设施不可用、进程树清理、对账分组。历史挂起样本本机实测为 1 pass / 1 skip / 1 fail，无挂起。

### 候选独有失败检出证明（evidence/m4）

向候选工作树临时注入必失败测试 `TestHY4CandidateOnlySentinel`，运行同一对账工具：

- 候选 `fail`、基线 `not_run` → 对账 `CandidateOnly=[TestHY4CandidateOnlySentinel]`、`Detected=true`。
- 临时测试在 finally 中移除，`SentinelRemoved=true`，工作树无残留。临时变体未进入产品提交。

### 正常主线对账（evidence/m4）

两个隔离工作树用主线实际用例跑同一入口，结果见 `evidence/m4/report.json`。

### 最终源码 HEAD 复跑（evidence/final-fix）

- quick 对账：15 例，13 pass / 1 fail / 1 skip，`CommonFailures=[TestV34UIAObjectDetailLabel]`，退出码 1。
- full + `-IncludeBuild`：1198 例，`CommonFailures=21`、`CandidateOnly=2`（`TestV34ModalCancelOnReflow`、`TestV34ModalResultDetail`）、`Unstable=16`，退出码 3；构建验收 `buildExit=0`、`bad=0`。
- 本机 `internal` / `go vet` 的隐藏重定向子进程退出码不可读，报告明确记为 `ExitConfirmed=false`，总门禁不返回 0。

## 双架构产物（evidence/m3）

构建入口 `scripts/build.ps1`。首次 M3 证据的源码 SHA 为 `75efebacd7bdef6e747c2902fca198c46fd52299`；联审修复后按最终源码 SHA `9f4c0595ddf03baaa040b9a834133ad85d4c0027` 重新构建，`buildExit=0`。两份产物哈希与 M3 相同，但 manifest 已绑定新的源码 SHA 与本轮新构建 mtime。

| 架构 | PE Machine | 长度 | SHA256 | 冒烟 |
| --- | --- | --- | --- | --- |
| x64 | `0x8664` | 24,205,312 | `AA5075FA5F41DAC7C9AC289A966A2103A8D090304A27EDD3B9A442EB11E1F05F` | PASS (`-smoke -render gdi`) |
| x86 | `0x014C` | 21,872,128 | `BFB69E4684B33F3D0EF7ECB25AA1F01FDC57C94D19C0ED4B64DD3E10663CD006` | PASS (`-smoke -render gdi`) |

两份产物清单均绑定源码 SHA、实际构建参数与工具链；构建前的旧产物被快照，重建后 mtime 变化才算本轮新构建。

## 退出码约定

0=全部通过；1=存在失败/挂起/中断/基础设施不可用；2=HEAD 不符或输入非法；3=候选独有失败或对账不完整。

## 未验证范围与剩余缺项

- **Win7**：未提供 XTLS/go-win7 SDK 与目标补丁级别 go.exe，未执行 Win7 构建；未实际访问目标机，**不宣告 Win7 实机通过**。
- **目标机/实机项**：Win7/Win10 手测、真实 IME、剪贴板、RDP、读屏、跨 DPI、前台独占对话框等需真实环境另行记录。
- **StatusBar/凭据**：工具仅做验收与对账，不修改产品代码、现有 UI 用例断言、其他 Agent 分支或真实用户数据。
- 部分 Start-Process 重定向隐藏进程在本机不暴露 ExitCode，工具以包级 go test -json 事件与自检 PASS/FAIL 标记兜底，并在报告 `ExitCodeSource` 字段如实记录来源，不伪造退出码。

## 联审假通过修复（c7a73a9a 后续）

修复对象为联审复现目录 `review-c7a73a9a/` 指出的四个假通过面和两个安全面：

- 总门禁改为逐用例状态 + 分块/阶段健康联合决策；包级失败、非零/不可确认退出、测试清单编译失败、full 缺阶段均不再返回 0。
- 逐用例 `pass` 如实保留；`ExitCodeSource` / `ExitConfirmed` 明确区分真实进程码、夹具 sidecar、包级事件与不可确认。
- 显式选择无匹配与 `go test -list` 编译失败分开：前者记录 `Unverified` 与门禁原因，后者直接 FAIL。
- `-IncludeBuild` 真实调用同一 build acceptance，`Build` / `BuildExit` / manifest 写入总报告；`-SkipDesktop` 真正不启动 UI 并列出未验范围。
- 短 SHA 由 Git 唯一解析，HEAD 必须等于完整 SHA；候选证明临时文件独占创建，同名冲突保留原字节并拒绝运行，`proof.json` 写失败返回 FAIL。
- `Unstable` 仅在实际复跑且状态变化后写入。

入口级回归 `scripts/verify/gate-regression.ps1` 对临时 git 夹具调用正常 `verify-windows.ps1` 入口，6/6 PASS；原 selftest 9/9 PASS；候选证明正常场景 `Detected=true`，同名冲突场景保留字节并返回 BAD_INPUT。正常双工作树对账与含构建完整档均按最终源码 SHA `9f4c0595ddf03baaa040b9a834133ad85d4c0027` 复跑；报告、退出码、完整哈希与产物哈希见 `evidence/final-fix/HASHES.md`。

源码修复提交与证据提交分两步：源码提交冻结被验收工具，证据提交只追加报告和哈希，不改动被测脚本。

## M6 联审收口（`905cceda`）

- **真实退出码**：原 PowerShell 5.1 下 UI 分块与 internal/vet 的隐藏重定向子进程 `ExitCode` 为空，只能记 `ExitConfirmed=false`。M6 改用 .NET `Process` 同时排空 stdout/stderr，PS 5.1 与 PS 7 均取得真实进程码；超时按精确 PID 清理并校验根进程消失，`CleanupDone=false`、`ExitConfirmed=false`、启动失败均进入门禁原因并返回非 0。
- **双侧清单**：候选与基线分别执行 `go test -list`；任一侧编译失败直接 FAIL。选择按侧独立生成并执行，报告 `Inventory` 区分 `CandidateOnlyExists`/`BaselineOnlyExists`/`CandidateNotSelected`/`BaselineNotSelected`；逐用例状态区分 `absent`、`not_selected`、`not_run`。仅基线存在的失败用例会实际运行并进入 `BaselineOnly` 与 `baseline-only-failure:*`，不再静默通过。
- **回归**：selftest 10/10（新增真实进程退出码场景），入口回归 7/7（新增仅基线清单场景），PS 5.1 与 PS 7 均通过；候选独有失败证明 `Detected=true`，sentinel 同名保护返回 BAD_INPUT 且原字节保留。
- **验收**：同一产品源码（两侧 `cmd/`、`internal/`、`go.mod`、`go.sum` 与基线 `f47561e0` 完全一致）的独立工作树对照；`TestV34ModalCancelOnReflow` 与 `TestV34ModalResultDetail` 各 3 轮双侧结果稳定；quick/full、双架构 PE/SHA256/smoke 与 Win7 构建证据见 [M6.md](M6.md) 与 `evidence/m6/`。
- **未验**：Win7 目标机实机、真实交互 IME、真实系统剪贴板（需隔离桌面并显式开启）、RDP/跨屏真实拖放、真实读屏。详见 M6 未验清单。

## M7 三项收口（`1fc1f017`）

- 桌面 quick 选择 0 个用例不再空跑通过：`quick-selection-empty` 进入门禁原因。
- 显式请求的名称两侧均不存在时，即使其他请求用例通过也失败：`explicit-selection-not-present:both:*`。
- 子进程放入 kill-on-close job object；根进程提前退出后，墙钟预算继续覆盖 stdout/stderr 排空，只有 job 的 `ActiveProcesses=0` 才报告 `CleanupDone=true`。
- 入口回归 10/10（新增零选择、显式双侧缺失、孤儿根进程三项），selftest 10/10，PS 5.1 与 PS 7 均通过。
- 以本地 main `704bae85` 为共同产品基线：quick 15/15 PASS exit 0；full 1247 例，9 项双侧共同失败、0 候选独有、build PASS、internal 双侧 exit 1，网关 exit 1。M6 的 25 项旧基线失败不再适用。详见 [M7.md](M7.md) 与 `evidence/m7/`。

## M8 Job 绑定时间窗（`a5b71681`）

- 根进程改为 job launcher：先在执行任何用户代码前打开父进程创建的命名 kill-on-close job 并把自身加入，再启动目标；彻底消除启动到 assign 的时间窗。
- 绑定失败（打不开 job 或自身 assign 失败）时不启动用户代码，返回 70/71，runner 记录 `CleanupScope=binding-failed`、`CleanupDone=false`、`BindingError`，门禁失败。
- 新增 loose child（根立即退出、子进程不持有输出管道）与绑定失败两个入口回归；现有“子进程持有管道”的 orphan-root 用例继续通过。
- 联审 repro：修前 `CleanupDone=true` 但 `ChildStillAlive=true`；修后 PS 5.1/7 均 `CleanupDone=true`、`ActiveProcessesAfter=0`、`ChildStillAlive=false`。
- selftest 11/11、gate-regression 12/12，PS 5.1 与 PS 7 均通过。详见 [M8.md](M8.md) 与 `evidence/m8/`。

## 干净性确认

- 候选工作树在候选独有失败证明后无 sentinel 残留；最终提交后工作树干净。
- 未终止用户应用、其他 Agent 进程或全机同名进程；仅按精确 PID 清理本工具启动的进程树。
- 用户工作区与活动设置未更改；隔离数据目录位于各 OutputDir 下，GOCACHE/GOPATH 保持本机真值。
