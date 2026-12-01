# DeepSeek UI 基线修复 · 15 项 Windows UI 用例交付报告

- 工作树：`D:/Codes/DevOpsTool/.cache/deepseek-ui-baseline-repair/worktree`
- 分支：`codex/deepseek-ui-baseline-repair`
- 基线：`6567d8468af05faeebd1ff340009e555ff9e03b1`（Merge native UI theme and scrollbar refinements）
- 源码 HEAD（构建基准）：`6df986b09a505e57a8dad000255208bcb5bab9ed`\n- 分支 HEAD：构建基准之后的报告/证据提交不修改源码（仅新增 `reports/`、`artifacts/ui-baseline-repair/`）；实际交付 HEAD 见交付说明
- 只在本任务分支本地提交；主线、其他 Agent 工作树和真实工作区配置未改动。

## 1. 结论

15 项目标用例全部修复并在最终源码上 **3/3 次通过**，无超时。四组里程碑各一个本地提交，另有一个证据/报告提交。

| 组 | 用例数 | 结果 | 提交 |
| --- | --- | --- | --- |
| M1 结果集交互 | 8 | 8/8 通过（3 次） | `f4e2aa2d7f9346dd5e385789741d5e8d0de4adfe` |
| M2 顶栏标签与窄窗布局 | 2 | 2/2 通过（3 次） | `f7bb3ba2b1b7a8585e3d786c6ca58b53fbd83fed` |
| M3 会话焦点与目标信息区 | 2 | 2/2 通过（3 次） | `a42cb0e02cea30c14a21de22f5b5d9522537b74b` |
| M4 SQL 历史详情与对象 UIA | 3 | 3/3 通过（3 次） | `6df986b09a505e57a8dad000255208bcb5bab9ed` |

除目标用例外，全量 `cmd/opstool`（按基线 known-hangs 选择器排除后）只剩 **4 项与本任务无关、在基线二进制上同样失败** 的审计单写者用例；工作树内 `./internal/...`、`go vet ./...`、双架构构建与双产物 `-smoke -render gdi` 全部通过。

## 2. 环境、选择器与复跑方法

- 主机：Windows 11 专业版 10.0.26300（amd64），交互桌面 Session 1，主屏 1707×1067，系统缩放 150%（AppliedDPI=144）。
- Go：`go1.26.1 windows/amd64`；GDI 渲染（`-render gdi`），非 D2D。
- 纯 UI 用例：`go test -c ./cmd/opstool` 生成测试二进制，逐条 `-test.run '^名字$' -test.count=1 -test.timeout 120s`，独立进程、有限超时；GDI 在内存 DIB/屏幕 DC 上真实绘制，不依赖窗口管理器。
- 全量用例：`go test ./cmd/opstool -count=1 -timeout 900s`，排除基线 `artifacts/core-sql-import-reliability/ui/known-hangs.json` 中的 53 个挂起项；挂起项再逐条 45s 有限超时单独复查（53 项，见 §6/§7.2）。最终覆盖全部 1226 个顶层用例。
- 数据/剪贴板：全部用例使用隔离临时目录与合成数据；剪贴板通过可注入的 `clipboardWriter` 替身，不写真实系统剪贴板。真实桌面仅用于构建产物的 smoke 与 DPI 相关绘制。
- 证据目录：`artifacts/ui-baseline-repair/`（原始日志与测试二进制），精简副本提交在 `reports/ui-baseline-repair/evidence/`。

## 3. 基线复跑（15 项）

同一基线二进制（`opstool-baseline.test.exe`，SHA256 `3227615C…5537`）逐条复跑两轮：

```text
baseline run #1: failed=15/15 timeouts=0
baseline run #2: failed=15/15 timeouts=0
```

全部稳定复现（2/2），无超时。历史报告中的 `baseline-ui-all-partitioned-summary.json` 也把这 15 项列入 failed，选择器一致。

| # | 用例 | 基线实际断言 | 超时 | 复现 |
| --- | --- | --- | --- | --- |
| 1 | `TestDay26ResultShortcutRespectsFocus` | `missing focus action filter at 0` | 否 | 2/2 |
| 2 | `TestDay26ResultRowIgnoresStaleHits` | 6 个子用例均 `stale row action changed the current selection` | 否 | 2/2 |
| 3 | `TestDay26ResultRowCannotRetargetClickDuringRepaint` | `click started on the old result and opened the new one` | 否 | 2/2 |
| 4 | `TestN30MouseSelectedRowCopyAfterRepaint` | `result copy after repaint: focus="toggle-drawer" copied=[]` | 否 | 2/2 |
| 5 | `TestD28ClipboardFailRetry` | `missing focus action result-copy-row at 0` | 否 | 2/2 |
| 6 | `TestDay28ResultArrowsFollowGridFocus` | `missing focus action filter at 0` | 否 | 2/2 |
| 7 | `TestDay28ResultCopyMouseIdentity` | 5 个子用例均 `missing focus action result-copy-row at 0` | 否 | 2/2 |
| 8 | `TestV4ResultPaginationUsesVisibleRows` | `page 1 displayed rows [0 1 2 3 4 5], page size 5` | 否 | 2/2 |
| 9 | `TestTopBarModuleLabelsRenderInFull` | 760 宽各 DPI：`full label needs N pixels, tab has N after the icon`；其余为 `selected label differs from its full rendering` | 否 | 2/2 |
| 10 | `TestV31LongLabelsAcrossModuleSwitch` | `width 760: long tab collided with controls or lost its label: … close={0,0,0,0}` | 否 | 2/2 |
| 11 | `TestV33SessionStableFocusRestore` | `no focus after first paint` | 否 | 2/2 |
| 12 | `TestV33TargetInfoKeepsFocus` | `focus="" want sql-target-info` | 否 | 2/2 |
| 13 | `TestSQLHistoryDetailWindowActions` | `missing focus action sql-histrow/1` | 否 | 2/2 |
| 14 | `TestD8ReplaceSameNameRecord` | `history row did not open` | 否 | 2/2 |
| 15 | `TestV34UIAObjectDetailLabel` | `incomplete UIA object details: …`（缺少 `readOnly` 节点） | 否 | 2/2 |

## 4. 已合并功能替代旧行为：旧契约 → 替代契约

以下不是"测试写错"，而是合并后的现行交互已经替换旧交互；按任务要求保留用户目标、更新断言，并在新契约下补足同等或更强的验证。

| 旧契约（基线测试假设） | 替代契约（现行产品） | 依据 |
| --- | --- | --- |
| 结果区上方有筛选输入框（动作 `filter`） | 结果面板已移除筛选框与工具条 | `ec9ba688 Results panel: remove filter box and its tool strip` |
| 翻页：`view.page` + 每页固定行数 | 虚拟滚动：所有行同一页，按可视窗口绘制 | `2ff0d547 Result grid: virtual scrolling…`；`paintGrid` 底部显示"已全部加载 · 虚拟滚动" |
| 结果网格有整体焦点容器 `result-grid` | 焦点单元是虚拟滚动的 `grid-row` / 选中单元格 `cell` | `2ff0d547` |
| 点击结果行会自动打开右侧详情栏（含"复制本行原值"按钮） | 点击只选中行；行复制按钮位于详情栏，Ctrl+C 作用于表格/复制控件 | 现行 `interaction_windows.go` 注释"普通点击只更新选中行，不再自动弹出详情侧栏" |
| Ctrl+C 只要焦点落在结果区域就复制 | 仅结果网格/行/复制控件拥有焦点时路由，输入框、查找、连接、导出等控件不路由 | 本任务 M1 验收："输入框/查找/筛选/连接选择器与结果表格各自处理键盘动作" |
| 顶栏页签宽度平均分配，窄窗压缩标签 | 按实测标签宽 + 图标通道 + 右侧余量排版，窄窗分级收紧留白与间距 | `23902f7c` 及其回归 |
| SQL 会话条常驻连接状态芯片 | 紧凑宽度先收纳连接芯片，宽度让给标签与翻页 | 界面规范"紧凑窗口先收纳低频信息" |
| 结果子标签 3 项，`执行历史` = 索引 2 | 5 项子标签（结果/消息/执行计划/耗时趋势/执行历史），`执行历史` = 索引 4 | `7c1e3c45 SQL v7: … five result tabs` |
| 会话条有可点击的 `sql-target-info` 目标胶囊 | 目标/状态胶囊只读；目标操作是工具栏"选择执行连接/切换数据库"下拉 | `5f6a3c4c SQL toolbar v6: … read-only context chip` |

## 5. 逐项根因与修复

### M1 · 结果集交互（8 项，提交 `f4e2aa2d`）

产物改动：

- `hit_windows.go` 的 `resultRowHit` 扩展使用：`cell` / `grid-row` 命中现在携带 `{快照, 会话 ID, 绝对源行号}`（`resultRowIdentity`）。
- `result_selection_windows.go`：新增 `reconcileResultSelection`、`resultRowActionCurrent`、`currentResultRowHit`。点击/键盘处理前校验命中仍属于当前会话、当前快照和当前可见顺序；结果快照被替换后旧选区立即失效。
- `paint_sql_windows.go`：结果面板绘制前调用 `reconcileResultSelection`。
- `interaction_windows.go`：`cell` / `grid-row` 分发走身份校验；鼠标按下记录完整命中身份，抬起要求同一身份；单元格按下后把重绘焦点目标设为该单元格，而不是遗留旧的 Tab 焦点。
- `result_cell_windows.go`：方向键的结果行移动接受真实的 `cell` / `grid-row` 焦点；去掉把选中行回写成旧"页码"的逻辑。
- `ui_followup_sql_rowcopy_windows.go`：`selectedResultRow` 校验选区快照；Ctrl+C 只在网格/行/复制控件焦点下路由。

逐项：

1. **TestDay26ResultShortcutRespectsFocus** — 旧夹具聚焦已删除的 `filter` 输入框；`result-copy-row` 按钮在详情栏而夹具未打开详情栏。修复：聚焦校验改为显式网格/复制控件白名单；夹具改用现行结果工具条按钮 `export` 并显式打开详情栏取得复制按钮。断言保留"非结果控件不复制、确认弹窗阻断、鼠标选中行即使不在 Tab 链也可复制"。
2. **TestDay26ResultRowIgnoresStaleHits** — 旧命中只有可见下标，结果替换/排序/筛选后会把旧命中改选到新顺序。修复：命中携带快照与源行号并在分发时校验。旧"page"子用例按虚拟滚动改为"结果被清空"（行下标在新顺序中不存在），其余 5 个子用例不变。
3. **TestDay26ResultRowCannotRetargetClickDuringRepaint** — 按下时结果被替换、重绘后抬起仍落到新行。修复：快照替换后重绘即清空旧选区；鼠标按下/抬起要求命中身份一致。第二个断言按现行契约改为"点击选中当前结果行且不自动打开详情栏"。
4. **TestN30MouseSelectedRowCopyAfterRepaint** — 单元格按下走立即选中分支并提前返回，`focusIndex` 停在顶栏 `toggle-drawer`，Ctrl+C 被焦点白名单拒绝。修复：按下时把重绘焦点目标指向被点单元格，重绘后焦点落在结果区，选中行仍可复制。
5. **TestD28ClipboardFailRetry** — 同 1 的 `result-copy-row` 可达性问题。修复后验证：剪贴板失败保留选中、给出"复制失败"提示，方向键可继续移动选中，重绘后重试复制第 2 行成功并提示"已复制"。
6. **TestDay28ResultArrowsFollowGridFocus** — 旧夹具聚焦已删除的 `filter` / `result-grid`。修复：方向键接受真实网格焦点单元；夹具改用 `conn-open`（非网格控件）和 `grid-row`（表格焦点）。确认弹窗期间仍不移动选中。
7. **TestDay28ResultCopyMouseIdentity** — 复制按钮在详情栏，夹具未打开详情栏；同时验证按下/抬起、快照替换（重绘前/后）、选中行变化、仅抬起 5 种身份场景。修复后 5/5 通过。
8. **TestV4ResultPaginationUsesVisibleRows** — 旧断言的"页码 1/2 + 每页行数"契约已被虚拟滚动替换，基线渲染 6 行而旧期望 5 行。按任务要求重写为：顶部从第 0 行开始连续可视窗口；滚动到底后末行必为最后一行、整段是结果尾部；筛选后期望 4 行匹配数据（证明计数跟随筛选而非旧页容量）。

### M2 · 顶栏标签与窄窗布局（2 项，提交 `f7bb3ba2`）

- `paint_shell_windows.go`：模块页签宽度 = 图标通道（11+15+6）+ 实测标签宽（常规/选中两种字重取大）+ 右侧余量（2 + 1px 字形外沿）。窄窗分两级收紧：常规留白 → 更小的品牌后间距/页签间隙；仍放不下才按所需宽度比例收缩。96–192 DPI 下 760/1000 宽均能完整绘制六个标签，且不越过主题按钮。
- `paint_sql_windows.go`：单个 SQL 会话标签宽度不得超过标签可视区（否则关闭按钮落在视口外、命中被裁掉）；紧凑宽度下先隐藏只读连接芯片，把宽度让给标签与翻页。
- `ui_v31_shell_restore_windows_test.go`：长标签夹具按现行布局更新——运行/停止在工具栏行，标签、关闭、新建查询、运行各自可点且互不重叠；增加四者中心命中的稳定性断言。

9. **TestTopBarModuleLabelsRenderInFull** — 根因：旧布局在 760 宽把可用宽度六等分，文字矩形比实测标签窄 3px，`DT_END_ELLIPSIS` 直接不绘制/截断；1000 宽时按钮有富余但绘制阈值仍按旧右内边距。修复后 8 个子用例（100/125/150/200% × 760/1000）全部通过，逐像素与独立完整渲染一致。实测窗口/缩放：760×520、1000×520 @ 96/120/144/192 DPI；交互桌面 1707×1067 @ 144 DPI。
10. **TestV31LongLabelsAcrossModuleSwitch** — 根因：760 宽时 220px 长标签被可视区裁到 154px，关闭按钮落在视口外不可点；同时旧断言假设运行按钮与新建按钮同排，而现行布局把运行/停止放到工具栏行。修复：标签宽度上限收敛到可视区，关闭按钮重新可点；夹具改为核对现行布局（标签/关闭/新建/运行各自命中、互不重叠、模块导航在模块切换前后完全稳定）。760 与 1000 宽均通过。

### M3 · 会话焦点与目标信息区（2 项，提交 `a42cb0e0`）

- `ui_v33_shell_focus_windows.go`：`restorePaintedFocus` 增加 `sameFocusControl`。结果行以"可见行号 + 列"作为控件身份，快照换代不再让同一行丢失焦点；行本身消失时仍保持 `focusIndex = -1`（明确的"无控件焦点"兜底，符合 `TestV33MissingRowDoesNotMoveFocusToAnotherRow`）。
- 焦点记忆仍按 `focusView{module, session}` 保存，切换视图时清空 `focusIndex`，不会把其他会话的命中索引带到当前会话。

11. **TestV33SessionStableFocusRestore** — 根因：夹具用已删除的 `result-grid` 容器作为焦点身份，真实绘制只注册 `grid-row`/`cell`，首次重绘后找不到焦点。修复：按现行虚拟滚动焦点单元改写 A→B→A 夹具，并给会话 A 一个真实结果集；修复后 A→B→A 焦点回到 A 的 `grid-row`，清空记忆的"修前对照"仍能证明旧行为不复现。
12. **TestV33TargetInfoKeepsFocus** — 根因：`sql-target-info` 胶囊在 SQL toolbar v6 已改为只读、不再注册命中；夹具手工构造的焦点动作在真实绘制中不存在。修复：按现行目标信息操作（工具栏"切换数据库"下拉）验证——只读胶囊不进入焦点链、切换数据库产生 Toast、重绘后焦点仍在该下拉上。

### M4 · SQL 历史详情与对象 UIA（3 项，提交 `6df986b0`）

- `app_windows.go`：新增命名结果子标签常量 `resultTabResults/Messages/Plan/Duration/History`。
- `ui_v16_sql_historydetail_windows.go`：`sqlHistoryVisible` 与关闭回焦兜底改用 `resultTabHistory`。
- `paint_sql_windows.go`：结果子标签分发改用命名常量；会话条紧凑布局修正（见 M2 第 10 项的补充修复）。
- `ui_v34_sql_preview_windows.go` + `paint_inspector_windows.go`：对象详情增加只读标记（可见徽标 + `uiaSQL.readOnly` 边界），实验 UIA 树据此发布 `readOnly` 节点。

13. **TestSQLHistoryDetailWindowActions** — 根因：五标签布局（`7c1e3c45`）把"执行历史"移到索引 4，但历史详情的可见性/回焦兜底仍硬编码旧三标签索引 2，真实绘制到索引 2 时画的是执行计划，历史行根本没有命中。修复后：点击帧内历史行绑定用户点中的记录；关闭按钮获得焦点且位于结果区；Esc 关闭；回焦到原记录（前插后索引 2）；再次关闭；切结果标签后详情消失且历史不再可见。
14. **TestD8ReplaceSameNameRecord** — 同 13 的根因（`history row did not open`）；另外验证"同名替换 + 前插"时详情仍绑定原记录，关闭后原记录已不存在则回焦到执行历史标签（索引 4）。复跑通过。
15. **TestV34UIAObjectDetailLabel** — 根因：只读标记对应的 `uiaSQL.readOnly` 在目标条移除后不再赋值，边界为空被 UIA 裁剪，`readOnly` 节点缺失。修复后：限定名节点、只读节点、所属会话的 `insp-preview-copy` 节点齐全；草稿 SQL 不进入 provider；对象切换后旧 `insp-preview-copy` 动作被拒绝（仅首次复制生效）。

## 6. 最终验证矩阵

| 项 | 命令/选择器 | 结果 | 证据 |
| --- | --- | --- | --- |
| 15 项目标用例 ×3 | 逐条 `-test.count=1 -test.timeout 180s` | 45/45 PASS，0 超时 | `final-15/*.log` |
| 全量 `cmd/opstool`（基线 known-hangs 选择器） | `go test ./cmd/opstool -count=1 -skip <53 项>` | 覆盖 1173 项：1071 PASS / 4 预存失败 / 98 条件跳过 | `m4-final-full.log` |
| 挂起项单独复查 | 53 项逐条 45s 上限 | 46 PASS / 5 FAIL / 2 SKIP / 0 超时；与基线二进制逐条对账一致 | `hangs-individual.log/.json`、`hangs-baseline-individual.log/.json` |
| 关联回归（主题/滚动条/Scintilla/SQL 导入批准/对象定位/UIA） | 定向选择器 | 50 PASS / 1 SKIP / 0 FAIL | `related-regressions.log` |
| `internal` 全包 | `go test ./internal/... -count=1` | 16 包全部 ok（`internal/core/audit` 367s） | `internal-tests.log` |
| 静态检查 | `go vet ./...` | 0，无输出 | `vet.log` |
| 双架构构建 | `.\scripts\build.ps1 -Arch all` | amd64/386 均成功 | `build.log` |
| amd64 产物 smoke | `OpsTool-Demo-x64.exe -smoke -render gdi` | exit 0，两条 PASS | `smoke-x64.out` |
| 386 产物 smoke | `OpsTool-Demo-x86.exe -smoke -render gdi` | exit 0，两条 PASS | `smoke-x86.out` |

产物（`dist/`，源码 HEAD `6df986b0…`）：

| 产物 | 大小 | SHA256 |
| --- | --- | --- |
| `dist/OpsTool-Demo-x64.exe` | 24,262,656 | `7F69956A417F7D66B0862AA84723334E1E06C095C785D54D0629E992E6DE4DD4` |
| `dist/OpsTool-Demo-x86.exe` | 21,949,440 | `ADF23792BED488467A597E54F143EEFC4EE32B67EB517944BC73EFD42246051D` |

测试二进制：基线 `3227615C…5537`，最终 `5AB18D169875EAA5C8F98580A90C44F48A37F1124B5B249E932E2011A142F3BE`。

## 7. 剩余失败 / 挂起 / 未实测

### 7.1 与本任务无关、基线同样失败（4 项）

`TestNV31G6BrokenSSHHealthyModules`、`TestNV31G7AuditFilterDetailCopy`、`TestNV31G10BrokenSSHConfigIsolation`、`TestNV31G59CloseAuditTempFiles`。

- 现象：`audit.open: state: 审计目录已有其他写者（同一审计根目录采用单写者策略）`。
- 对账：用基线二进制逐条复跑，断言与失败行完全一致（`artifacts/ui-baseline-repair/baseline-individual/` 之外的 `nv31` 复跑记录），非本次改动引入。
- 原因：这些用例在同一测试内对同一审计根目录二次 `initLive`，而现行单写者锁按设计拒绝第二个写者；属于用例与 G92/G95 单写者契约的冲突，不在 15 项范围内，未修改。

### 7.2 基线 known-hangs（53 项）逐条复查

基线把这些用例列为挂起（可能是聚合运行资源竞争/状态泄漏导致）。用最终二进制与基线二进制、同一 known-hangs 选择器逐条有限超时复查，两边结果**完全一致**：

| 二进制裁 | PASS | FAIL | SKIP | TIMEOUT |
| --- | --- | --- | --- | --- |
| 基线 `opstool-baseline.test.exe` | 46 | 5 | 2 | 0 |
| 最终 `opstool-final.test.exe` | 46 | 5 | 2 | 0 |

- 5 项 FAIL 两边相同：`TestV34CompactGrid`、`TestV34DarkGrid`、`TestV34HighDPIGridClip`、`TestV34MultiWindowHits`、`TestV34WideTableReachable`（均为 `ui_v34_sql_export3_windows_test.go` 的 "grid missing/0 hits"，说明 10k 行结果网格在这些夹具的窗口尺寸/DPI/多窗口路径下未产生命中，属既有缺口）。
- 2 项 SKIP 两边相同：`TestV34FocusCloseModal`、`TestV34ModalConnPicker`（`conn picker unavailable`）。
- 0 项超时；说明基线"挂起"主要是聚合运行下的资源/状态竞争，单独隔离后多数通过，且本任务修复未改变该集合的行为。

### 7.3 条件跳过（98 项，非本次改动）

全量运行中 98 项为既有 `t.Skip` 条件跳过（真实 Scintilla 面板不可用、连接选择器/实时桥不可用、需要真实库或真实对话框等），与基线行为一致；本任务没有新增或修改任何 Skip，也没有把失败改成 Skip。

### 7.4 未实测（环境/权限限制）

- 真实 PostgreSQL / SQL Server 结果集与真实系统剪贴板：本次全部走合成数据与注入的剪贴板替身。
- 真实实体键盘/输入法、Narrator/UIA 客户端、真实 96/120/192 DPI 显示器：仅以测试夹具在 96/120/144/192 DPI 合成绘制，桌面实测为 144 DPI。
- Win7 x86/x64、Win10 独立机、异 DPI 多屏、负坐标屏、RDP 会话：未在本机实测。
- 待人工确认的产品取舍：窄窗隐藏连接状态芯片（任务验收允许的"紧凑先收纳低频信息"）与 `执行历史` 标签索引统一为 4（修正了历史详情在真实五标签布局下不可达的问题）。

## 8. 证据路径

原始日志与测试二进制：`artifacts/ui-baseline-repair/`

```text
artifacts/ui-baseline-repair/
├─ baseline-individual/*.log         # 基线逐条（第一轮，15 项）
├─ baseline-second/*.log             # 基线逐条（第二轮复现）
├─ final-15/*.log                    # 最终源码逐条（第一轮，15 项）
├─ m1-full-suite.log                 # M1 后全量（含 subtest 细节）
├─ m1-after-full.log
├─ m4-full.log
├─ m4-final-full.log                 # 最终全量（known-hangs 选择器）
├─ related-regressions.log           # 主题/滚动条/Scintilla/导入批准/对象定位/UIA
├─ internal-tests.log
├─ vet.log  build.log
├─ smoke-x64.out / smoke-x86.out
├─ nv31-final.log                    # 4 项基线同样失败用例在最终二进制的复跑
├─ hangs-individual.log/.json        # 52 项挂起逐条复查（最终二进制）
├─ hangs-baseline-individual.log/.json # 同选择器基线二进制对账
└─ opstool-baseline.test.exe / opstool-final.test.exe
```

精简副本与可复跑脚本：

- `reports/ui-baseline-repair/REPORT.md`（本文件）
- `reports/ui-baseline-repair/evidence/`（15 项三轮日志、全量失败摘要、挂起对账、构建/冒烟/静态检查日志）
- `artifacts/ui-baseline-repair/run-hangs.ps1`、`run-hangs-baseline.ps1`（有限超时复查脚本）
