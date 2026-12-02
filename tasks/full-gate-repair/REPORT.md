# OpsTool 主线 full 门禁收口 · 最终报告

## 基准与提交

| 项 | 值 |
| --- | --- |
| 本地 main（开工实际 SHA） | `d6baac21e2554a158ed754cc89f17c707435a65a` |
| 任务分支 | `codex/deepseek-full-gate-repair`（从 main 创建） |
| HY4 工具 | M9 工具 `c025d56d`（`codex/deepseek-hy4-gate-closeout` 工作树） |
| M1 提交 | `337d22a72cae3e441a940ae796f5f271940f8e25` |
| M2 提交 | `1af5401760cb290d18839d9ce5d35e53686da93f` |
| M3 诊断提交 | `f0225a369eaa5f9ea9df4d17af6f6cc222ae6544` |
| M3 修复提交 | `3dbfb95db8ad5c01b557dc781600c096ec6afed7` |
| M4 跨档基准提交（最终产品代码 SHA） | `b654a63b3a315e48daab4c179da2ebcef92d57a0` |
| 证据提交（最终分支 HEAD） | 见联审回报（本目录所在提交） |

仓库规则读取：`README.md`、`AGENT.md`、`docs/development.md`。全程只在任务分支本地提交，main 未改动、未推送。

工作树：

| 用途 | 路径 | HEAD |
| --- | --- | --- |
| 候选 A（任务分支） | `.cache/deepseek-full-gate-repair/worktree` | `b654a63b` |
| 候选 B（独立 detached） | `.cache/deepseek-full-gate-repair/second` | `b654a63b` |
| 原基线 | `.cache/deepseek-full-gate-repair/baseline` | `d6baac21` |

## M4 后续：跨档 10 万条基准（`b654a63b`）

在 M3 单文件批量写入的基础上，按历史顺序把 10 万条分布到 10 代归档（`.10` 最老 … `.1`）+ 活动文件，每个文件单独 `Sync`。新增断言：11 文件布局、冷开 100,000 条/0 损坏、边界顺序、offset=9198 limit=20 的分页从 `.10` 跨到 `.9`、`cfg-0920` 链 10 条来自 2 个文件；原有首屏/offset 50000/NewestFirst/详情/内存断言保留。默认 60s 基准 **3.20s PASS**。

两个独立工作树（均为 `b654a63b`）默认超时 full `-IncludeBuild`：

| 主机 | 候选/基线 | 结果 | internal | vet | build | Gate |
| --- | --- | --- | --- | --- | --- | --- |
| PS 7 | 1247 / 1247 | 0 fail | 0 / 0（27.1s / 27.4s） | 0 / 0 | exit 0，bad 0 | **0** |
| PS 5.1 | 1247 / 1247 | 0 fail | 0 / 0（33.2s / 31.9s） | 0 / 0 | exit 0，bad 0 | **0** |

双架构 SHA256 与 M3 验收一致（`C26185D6…42340` / `FAC43C2A…41ED`）。详见 `M4.md` 与 `evidence/m4/`、`evidence/gates/m4-*`。


## 修前：9 项失败与 internal 非零

修前证据：M9 基线 full 报告 `.../evidence/m9/main/full-ps7/report.json`（共同基线 `d6baac21`）。9 项共同失败与本机 internal 非零：

| 组 | 用例 | 修前现象 |
| --- | --- | --- |
| M1 | TestNV31G10BrokenSSHConfigIsolation | `audit.open: 已有其他写者` |
| M1 | TestNV31G59CloseAuditTempFiles | 同上 |
| M1 | TestNV31G6BrokenSSHHealthyModules | 同上 |
| M1 | TestNV31G7AuditFilterDetailCopy | 同上 |
| M2 | TestV34CompactGrid | `grid missing in compact` |
| M2 | TestV34DarkGrid | `grid missing in dark` |
| M2 | TestV34HighDPIGridClip | `grid missing at 144dpi` |
| M2 | TestV34MultiWindowHits | `grid hits: 0 0` |
| M2 | TestV34WideTableReachable | `grid/page not reachable with 10k rows` |
| M3 | internal `TestSnapshotBenchmark100K` | 60s 门禁超时，栈在 `FlushFileBuffers` |

原基线 `d6baac21` 复现：9/9 FAIL（`evidence/target-tests/baseline-nine-fail.log`）。

## 修复摘要

- **M1（测试夹具）**：4 项在同进程内重开同一审计根目录前未释放 G92 单写者锁。G10/G6 先关闭旧 `d.live`，G7 关闭重开探测 `hist2`，G59 在 `cancelWindowWork` 后执行后端收尾 `d.live.close()`；G10 补 `hwnd=1` 让异步 SSH 状态回投。产品单写者拒绝逻辑未改；关闭后重开、第二写者拒绝、坏配置隔离、历史详情/复制、关停清理断言保留。详见 `M1.md`。
- **M2（测试契约）**：v33 起结果网格不再有整体 `result-grid` 容器，命中单元是虚拟滚动行 `grid-row` + `page`。布局/绘制/命中正常（同场景实测 `grid-row:5`、`cell:10`），5 项测试改为断言 `grid-row`（宽表兼容 `page`），保留紧凑/暗色/144DPI/多窗口/10k 行与边界校验。详见 `M2.md`。
- **M3（测试 setup）**：测试测量的是快照读取/分页/对账资源，却在 setup 用 `Append` 逐条 fsync 10 万次（实测 1.74–1.77ms/条，独立 119.14s，连续运行时 >300s）。改为同格式一次写入 + 单次 `Sync`，冷开存储断言 `ReadAll=100000、corrupt=0`，保留全部 10 万条、分页、详情、CorrID 和内存断言。默认 60s 下 4.46s 通过；逐条 fsync 契约仍由其他审计测试覆盖。详见 `M3.md`。

## 候选对原基线（HY4）

### 最终 9 项定向对账（候选 `3dbfb95d` vs 基线 `d6baac21`）

full 模式 + `-IncludeBuild` + 显式 9 项：

| 指标 | 结果 |
| --- | --- |
| 候选 9 项 | 9 PASS / 0 FAIL |
| 基线 9 项 | 0 PASS / 9 FAIL |
| `CommonFailures` | 0 |
| `CandidateOnly` | **0** |
| `BaselineOnly` | **9**（即目标失败） |
| internal | 候选 exit 0；基线 exit 1（旧版 100k fsync setup，默认 60s 超时） |
| vet | 0 / 0 |
| build | exit 0，`bad=0`，双架构 smoke exit 0 / `process` / clean |
| 总门禁 | **exit 1**，原因 `baseline-only-failure:*` 与 `CoreInternal-nonzero:baseline` |

按任务要求保留 baseline-only 与非零退出；无候选独有失败。证据：`evidence/gates/final-cand-vs-base-9/`。

### 修正前全量候选对原基线（记录）

候选 `f0225a36`（M1/M2 已修，M3 未修）vs 基线 `d6baac21`，`-GoTestTimeoutSec 180 -WallTimeoutSec 240`：

- 候选 1247 项 0 fail；基线 9 项 fail；`candOnly=0`、`baseOnly=9`。
- 候选 internal exit 0；基线 internal 180s 超时 exit 1。
- build exit 0、双架构 smoke 正常；总门禁 exit 1（baseline-only + internal）。
- 证据：`evidence/attempts/hy4-cand-vs-base-ps7-timeout180/`。

## 最终双工作树门禁（同一修复源码 `3dbfb95d`）

两个独立工作树 A/B 均为 `3dbfb95d`，用 HY4 正常入口跑 quick / full `-IncludeBuild`，默认超时（60s 测试 / 90s 墙钟）：

| 主机 | 模式 | 候选/基线 | 结果 | internal | vet | build | Gate |
| --- | --- | --- | --- | --- | --- | --- | --- |
| PS 7 | quick | A / B | 15 / 15 pass | — | — | — | **0** |
| PS 7 | full + build | A / B | 1247 / 1247，0 fail | 0 / 0 | 0 / 0 | exit 0，bad 0 | **0** |
| PS 5.1 | quick | A / B | 15 / 15 pass | — | — | — | **0** |
| PS 5.1 | full + build | A / B | 1247 / 1247，0 fail | 0 / 0 | 0 / 0 | exit 0，bad 0 | **0** |

full 每次 64 个分块（双侧各 32）：无非零退出、无超时、`CleanupDone=true/job`、`ActiveProcessesAfter=0`。PS7 internal 墙钟约 29.4s/30.2s；PS5.1 约 30.6s/40.1s。两个主机的双架构产物 SHA256 完全一致：

| 架构 | PE | 长度 | SHA256 | GDI smoke |
| --- | --- | --- | --- | --- |
| x64 | 0x8664 | 24,337,408 | `C26185D6D83D11B804D3B39CF7C0D2FFA1E88DF83F69BA3E5E65733139642340` | exit 0 / process / confirmed / clean |
| x86 | 0x014C | 22,014,976 | `FAC43C2A8B3CB1F19B685BC9E48705609BAE2F8BB957FAC817866338B88941ED` | 同上 |

证据：`evidence/gates/final2-ps7-quick/`、`final2-ps7-full/`、`final2-ps51-quick/`、`final2-ps51-full/`（含 build manifest 与 smoke 日志）。

## 入口回归（HY4 工具）

| 主机 | selftest | gate-regression |
| --- | --- | --- |
| PS 7 | 11/11 PASS | 12/12 PASS |
| PS 5.1 | 11/11 PASS | 12/12 PASS |

证据：`evidence/gates/entry-ps7-*`、`entry-ps51-*`。

## 实测失败记录

1. **首次最终 PS7 full（300s/360s）未绿**：基线 internal 305s 超时（M3 修复前的 100k fsync setup）；另有真实桌面键盘/顺序抖动——候选 `TestNV18G1DownloadInjectedDialog` fail（自动 rerun pass → `Unstable`），基线 `TestD8ReplaceSameNameRecord` panic（`onKeyDown→runCurrent` 时 `d.mock=nil`；栈显示 Enter 走了 Ctrl+Enter 运行分支，`ctrlDown()` 读取真实键盘状态），同块 `TestD8CloseKeepsHistoryTab` 因此 `interrupted`。两侧同一源码，非候选差异。证据：`evidence/attempts/final-ps7-full-300s/`。
2. 上述候选 UI 抖动在 M3 修复后用默认超时复跑 PS7/PS5.1 full 均未复现，两次 full 全绿；记录为真实桌面环境的偶发抖动，不掩盖。
3. 候选对原基线的两次运行中，基线 internal 分别 180s/60s 超时，属旧版测试 setup 的 fsync 成本，不是产品运行时缺陷。

## 未验

- Win7 目标机、真实 IME/剪贴板/RDP/读屏（同 M6–M9，需要目标环境）。
- 真实 PostgreSQL/SQL Server 实例联调不在本次 full 范围。
- 本次未改产品业务代码；9 项失败均为测试夹具/契约问题，internal 为测试 setup 问题。
- main 保持 `d6baac21` 原状，未推送。

## 证据索引

- `M1.md`、`M2.md`、`M3.md`
- `evidence/target-tests/`：基线 9 项失败、候选 3 次连续 9/9
- `evidence/m3/`：benchmark 长超时通过、60s 超时栈、卷/磁盘信息
- `evidence/gates/final-cand-vs-base-9/`：最终候选 vs 原基线
- `evidence/gates/final2-*`：双工作树 quick/full + 构建/冒烟
- `evidence/gates/entry-*`：PS7/PS5.1 入口回归
- `evidence/attempts/`：修正前失败尝试与 300s full 的实测失败
- `HASHES.md`：证据文件 SHA256
