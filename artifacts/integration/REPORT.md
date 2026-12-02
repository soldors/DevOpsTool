# SQL Phase Closeout → Integration 交接

日期：2026-12-02（Asia/Shanghai）

## 0. 主线推进后的设置重构合流（2026-12-02）

主线在本轮期间从 `a9a6ec7c` 推进到 `77ac2e6e`（`523659de` Add persistent native workbench settings、`77ac2e6e` Keep settings on the workbench monitor）。原报告的基线因此失效，已按新主线重做冲突与验收对照。

| 项 | 值 |
| --- | --- |
| 新主线基线 | `77ac2e6e7a8818bab64bbeeb6bb9a4e638b3969d`（main） |
| 设置重构提交 | `b358ef6f` Refactor settings modal and accent system |
| 新合流提交 | `795ff50e` Merge commit `77ac2e6e` into `codex/deepseek-sql-phase-integration` |
| HY4 候选 | `795ff50e` |
| HY4 报告 | `artifacts/hy4/compare-main-77ac2e6e-rerun/report.json` |
| HY4 结论 | `GATE exit=0`；commonFail=0、commonHang=0、candOnly=0、baseOnly=0、notRun=0、unstable=0 |

### 0.1 冲突处理

- 主线 `523659de` 自带一套 6 分区设置窗（`settings_window_windows.go`）和偏好测试（`settings_windows_test.go`）。该实现保存即关闭、无全窗遮罩、使用选择行而非 Toggle、没有应用/取消快照语义，与本次 5 页实时预览重构不相容；合流时由新实现取代，两个旧文件不进入候选。
- 主线的非设置窗口能力保留为只读兼容层 `settings_preferences_windows.go`：结果/历史行高、SSH 终端字体与高亮、对象树分页选择仍可读取；真正的持久化统一写入 `AppSettings` / `%APPDATA%\OpsTool\settings.json`，避免双模型双写。
- 对象树分页新增 `ExplorerPage` 字段并持久化；主线的 50/100/200/500/全部选择继续可用。
- `nativeWindow` 冲突保留 `settingsDlg`、`baseDPI`、`settingsModalDirty`、`sshPreferenceFont`；主线 `settingsWindow`/`prefs` 字段不恢复。
- `theme_windows.go` 删除主线 `themeWithAccent` 的硬编码蓝/青 token，统一走 `newThemeAccent` + `Accent*` 六令牌。
- `internal/editor` 冲突保留 `Options`/`SetEditorOptions` 与 `accentCaret`/`accentSelBack`；主线 `SetPreferences` 不恢复。
- `-open settings` 保留；`-smoke` 时跳过打开设置，避免自检的 SQL 补全焦点被设置窗口抢占。
- README 改为 5 页设置、实时预览、`%APPDATA%\OpsTool\settings.json` 与新版按钮语义。

### 0.2 验收

| 场景 | 证据 | 结果 |
| --- | --- | --- |
| 仓库全量（串行） | `go test ./... -p 1`，2026-12-02 | PASS |
| 静态检查 | `go vet ./...` | exit 0 |
| HY4 候选/基线 | 1290 / 1283 个测试；首轮基线 chunk 29 发生 wall-timeout，提升到 `GoTestTimeoutSec=180`、`WallTimeoutSec=240` 后重跑 | `GATE exit=0` |
| 双架构构建 | x64 `D61CDEC382807C8238F48A76B9A1ACEDB1008201D891172AA66DE963B3FF54E1`；x86 `4A8C4C8153FDFAC0EAA02D4C8CF30F61264BD248E8AAE3402F2DD45EF71865BD` | PASS |
| GDI Smoke | x64/x86 `-smoke -render gdi` | 均 exit 0 |
| 设置真实窗口 | `GLM_SETTINGS_WINDOW=1 go test -run TestSettingsModalRealWindow` | PASS |
| 设置 5 页截图 | `GLM_SETTINGS_SHOT=...`，浅/深/144/192 DPI | PASS |

首轮 HY4 的基线 chunk 29 中断不是候选失败；隔离复跑 `TestV6SQLInputRoutesKeepBrowseAndExecutionSeparate` 通过，第二轮基线全绿。

## 1. 分支与提交

| 项 | 值 |
| --- | --- |
| 集成分支 | `codex/deepseek-sql-phase-integration` |
| 集成工作树 | `D:/Codes/DevOpsTool/.cache/deepseek-sql-phase-integration/worktree` |
| 起点 / 主线基线 | `a9a6ec7c72baeb586c7795c8c59a74cf7946c2a3`（main，未改动） |
| 来源 | `codex/deepseek-sql-phase-closeout` @ `8876687ffdbb9c859a3be19e7c4b42899aa4138c` |
| 集成合并提交 | `246ac02c312e38e55a2e4e42ba02a52c0ebfb96f` |
| 合并双亲 | `a9a6ec7c72baeb586c7795c8c59a74cf7946c2a3` + `8876687ffdbb9c859a3be19e7c4b42899aa4138c` |
| 集成回归提交 / HY4 候选 SHA | `8549767d891926160cde48dabcf103edeba23657` |
| 最终交付 HEAD | evidence commit（本报告所在提交；仅新增 `artifacts/integration` 与 `.gitignore`） |

> HY4 的候选代码 SHA 为 `8549767d`。最终 evidence commit 对
> `cmd/ internal/ go.mod go.sum` 没有改动，`git diff 8549767d..HEAD -- cmd internal go.mod go.sum` 为空。

来源 7 个提交：

1. `7688d3ed` Fix grid scrollbar drag mapping and adaptive row numbers
2. `8e11fa67` Record grid scrollbar fix evidence
3. `ce5d78a5` Fix empty explorer actions, menus, controls, and collapse context
4. `28ab03f8` Record explorer interaction evidence
5. `69a355f7` Add persistent favorites and SQL history stores
6. `252f1133` Record favorites and history evidence
7. `8876687f` Complete favorites and SQL history UI

## 2. 冲突解决

实际内容冲突只有两处；其余文件由 Git 自动合并。

### 2.1 `cmd/opstool/interaction_windows.go`

冲突位于 `onMouseDown` 开头。

- 保留主线：`d.gridReleaseSuppress = false`，确保上一次捕获丢失留下的“抬起抑制”不影响本次点击。
- 保留来源：`d.clearExplorerTooltip()`，鼠标按下时立即关闭收藏/历史 SQL 预览。
- 两行同时保留，没有改变主线框选手势的开始、捕获释放和旧结果失效判定。
- 自动合并同时保留了主线的 `gridSelectionCapture`、`getCapture`、`releaseGridSelectionCapture`，以及来源的 tooltip、`sql-obj-search` 键盘路由。

### 2.2 `cmd/opstool/native_windows.go`

冲突位于 `nativeWindow` 字段区。

- 保留主线私有浏览态：`explorerSelectedNode tabContext`、`connStatus statusBarConnCache`。它们用于对象树浏览态、右键/搜索/详情，并与标签执行上下文、左下角连接状态栏隔离。
- 保留来源持久化与 UI 字段：`favoritesStore`、`historyStore`、`explorerTip`、`explorerTipTimer`、`snippetDlg`、`lastExplorerOpenKey/At`。
- 不恢复来源旧字段 `explorerCtx`。主线已把它替换为 `explorerSelectedNode`；重新引入会破坏“浏览对象不改执行目标/状态栏”的主线验收语义。
- 来源新增测试 `explorer_regression_v39_test.go` 中剩余的 `explorerCtx` 断言改为等价的 `explorerSelectedNode`，断言内容与场景不变。
- 自动合并保留了来源的 `loadSQLStores()` 启动加载、`wmMouseLeave` tooltip 清理，以及主线的鼠标捕获、会话焦点、关闭路径。

### 2.3 自动合并审计

- `sql_explorer_windows.go` 的连接浏览上下文继续使用主线的 `record.Database`，不恢复来源旧的 `firstNonEmpty(s.queryDatabase, record.Database)`，避免对象树浏览重新污染执行库。
- `explorer_menu_v5_windows.go` 保留主线的结果菜单快照/会话守卫，同时加入来源收藏菜单、菜单 panic 兜底与菜单打开时会话引用。
- `showResultContextMenu` / `showColumnContextMenu` 的 `resultBound`、快照指针和结果页守卫未被来源改动覆盖；回归通过。
- `onRunEvent` 仅在 `lateEventBelongsTo` 通过后的终态调用 `finishSQLHistory`；成功/失败/取消/超时/只读拦截各只落一条历史，重复终态被现有 runID 归属逻辑拦截。
- 收藏/SQL 历史仓库没有文件句柄需要关停；每次增删改同步原子落盘。`loadSQLStores` 在 `loadUIConfig` 之后、首个会话激活之前把历史与收藏节点 ID 回填到所有会话。
- 历史右键“打新标签”不执行 SQL；`v4OpenHistory` 只调用 `newExplorerQuery`，集成回归单独断言 `runningSession == -1`、`runSQL == ""`、`runID == ""`。
- 自动合并保留来源的对象树空态/展开折叠/菜单、滚动条拖拽映射和自适应行号；主线对应入口回归全部通过。

## 3. 回归

| 场景 | 命令 / 证据 | 结果 |
| --- | --- | --- |
| 来源新增回归 | `go test ./cmd/opstool -run <source suite>`，日志 `source-regressions.log` | 23 pass，3 个需环境变量的截图/真实窗口用例 skip |
| 主线路由/焦点入口 | `mainline-entry-regressions.log` | 全 PASS，含 V31、V33、V4 分页、Day26/Day28 结果路由、D8、SQL 历史详情 |
| 对象树与上下文隔离 | `explorer-context-regressions.log` | 全 PASS，含浏览不改活动标签上下文、上下文面板互斥、收藏/历史 |
| 关停与焦点清理 | `close-cleanup-regressions.log` | 全 PASS，含脏标签确认、关闭标签、并发关闭演练 |
| `cmd/opstool` 全量 | `cmd-opstool-merged.log` | PASS，约 68.2s |
| 历史打开不自动执行 | `TestIntegrationHistoryOpenNoAutorun`，`history-coldreopen.log` | PASS |
| 收藏/历史冷重开 | `TestIntegrationStoresColdReload`，`history-coldreopen.log` | PASS |
| 真实片段窗口保存 | `GLM_SNIPPET_WINDOW=1 go test ... TestV40SnippetDialogRealWindow` | PASS（本地临时 AppData，退出后无用户数据残留） |
| internal 显式全量 | `internal-all.log` | 首次 `TestC3685DemoExecution` 偶发失败：2.00s 无终态事件；同用例单独 `-count=5` 全 PASS（`exec-flake-rerun.log`），internal 全量重跑 PASS（`internal-all-rerun.log`） |
| `go vet ./...` | `vet-all-final.log` | exit 0 |

`TestC3685DemoExecution` 首次失败与产品改动没有可复现关联；HY4 的 internal 阶段在候选/基线共 4 次 full 运行均 exit 0，单独 5 次也通过。保留该首次失败记录，不把它改写成通过。

## 4. HY4 门禁

工具：主线已有 `scripts/verify-windows.ps1`（HY4）。

- 候选工作树：集成工作树，`8549767d`
- 主线基线：`D:/Codes/DevOpsTool/.cache/deepseek-sql-phase-integration/baseline-a9a6ec7c`，`a9a6ec7c`
- 第二候选工作树：`D:/Codes/DevOpsTool/.cache/deepseek-sql-phase-integration/candidate-b-8549767d`，`8549767d`
- 所有 quick/full 桌面用例串行运行，未并发启动另一组桌面用例。

| 门禁 | 模式 | 测试数（候选/基线） | 共同失败 | 候选独有 | 基线独有 | unstable | internal C/B | vet C/B | build | gate exit |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 候选 vs 主线 | full + build | 1275 / 1247 | 0 | 0 | 0 | 0 | 0/0 | 0/0 | 0 | **0** |
| 双工作树 PS7 | quick | 15 / 15 | 0 | 0 | 0 | 0 | — | — | — | **0** |
| 双工作树 PS7 | full + build | 1275 / 1275 | 0 | 0 | 0 | 0 | 0/0 | 0/0 | 0 | **0** |
| 双工作树 PS5.1 | quick | 15 / 15 | 0 | 0 | 0 | 0 | — | — | — | **0** |
| 双工作树 PS5.1 | full + build | 1275 / 1275 | 0 | 0 | 0 | 0 | 0/0 | 0/0 | 0 | **0** |

报告：

- `hy4/compare-main-report.json`
- `hy4/dual-quick-report.json`
- `hy4/dual-full-report.json`
- `hy4/dual-quick-ps51-report.json`
- `hy4/dual-full-ps51-report.json`
- 构建清单与 smoke 日志同目录。

所有 `GateDecision.Reasons` 为空，`Unverified` 为空；候选/基线 internal、vet、build、x64/x86 smoke 均为 exit 0。

## 5. 构建与 smoke

`.\scripts\build.ps1 -Arch all`：exit 0。

| 架构 | 长度 | SHA256 | PE |
| --- | --- | --- | --- |
| x64 | 24,521,728 | `75975B0FB3E401311A4F2C5494803B06F0A03C01CE4EE36F0560357E3CEEB7F9` | `0x8664` |
| x86 | 22,185,472 | `755D7C143341288B96F6417C6FCAAEAFE8613CA82A6EF6DD15D83BD5059A3821` | `0x014C` |

GDI smoke：

- x64：exit 0，PASS
- x86：exit 0，PASS

日志：`build.log`、`hy4/dual-full-smoke-x64.log`、`hy4/dual-full-smoke-x86.log`。

## 6. 未验项

- Win7 实机与 Win7 SDK 构建未执行；仅默认 Windows 11 x64/x86 构建。
- 真实 PostgreSQL / SQL Server / SSH / SFTP 联调不在本次门禁范围；本地 live 测试依赖外部环境，未作为通过条件。
- 真实 IME、系统剪贴板、RDP、读屏和人工视觉走查未执行；自动化 GDI smoke 通过。
- D2D 渲染未跑；门禁固定 `-Render gdi`。
- `TestC3685DemoExecution` 首次 internal 全量失败为不可复现偶发；已保留首次日志与隔离/全量复跑结果，未做产品代码修改。
