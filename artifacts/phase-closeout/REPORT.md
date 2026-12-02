# SQL Phase 1–3 / 批量导入收口报告（DeepSeek）

工作树：`D:/Codes/DevOpsTool/.cache/deepseek-sql-phase-closeout/worktree`
分支：`codex/deepseek-sql-phase-closeout`
起点：`091d0c9f`；Core 审定端点：`250af0b1`（已合入）。

## M1 · Core 收件与单一导入路径

- 合并 `codex/core-sql-import-reliability@250af0b1`，保留 Core 历史；冲突仅在
  `internal/adapters/{mssql,postgres}` 与 `internal/core/datatransfer/transfer.go`，按 Core
  实现收口。
- 删除主线自建的 `ImportStream`/`ImportRowsStream` 事务编排；适配器仅保留 Core
  `InspectImportTable` / `OpenImport` / `RunImport`。旧 `ImportRows` 由 Core 保留并拒绝
  `continueOnError`。
- 向导改为 `Preflight → Confirm → ValidateTarget/Source/Table/Confirmation → RunImport`：
  - 确认绑定源文件/工作表、表头、映射、目标库/schema/表和清空批准；
  - 运行前重新哈希源文件并复核表结构，变化即要求重新预检/确认；
  - 不再由 UI 单独执行 CREATE / TRUNCATE；
  - 新增“允许本次导入写入目标”显式开关，普通查询仍只读；
  - 进度区分 `RowsRead/RowsStaged/RowsCommitted/RowsSkipped/RowsFailed/RowsUnknown`；
  - `CommitUnknown/RollbackUnknown/PartialUnknown` 明确提示独立核对，不显示“已回滚”。

证据：`cmd/opstool/import_core_windows_test.go`（预检/确认/运行、未知终态）。

## M2 · XLSX 共享字符串有界读取

- 新增 `internal/core/datatransfer/xlsx_shared.go`：一次解析 `sharedStrings.xml`，把每个
  `<si>` 文本写入临时文件，仅保留 `int64` 偏移 + `int32` 长度 + 128 条 LRU；`Close` 删除临时文件。
- `StreamXLSX` 经磁盘表解析共享字符串；保留内联字符串、富文本、`rPh` 跳过、坏索引/坏 XML 拒绝。
- 实测（本机，隔离临时文件）：

| 样本 | 行数 | 文件 | 耗时 | 峰值堆 | 结束后堆 | 累计分配 | 临时文件 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 100k×2 列 | 100,000 | 1 MB | 780 ms | 3 MB | 2 MB | 130 MB | 0（共享字符串很小） |
| 1M×2 列 | 1,000,000 | 10 MB | 9.0 s | 3 MB | 1 MB | 1,309 MB | 0（共享字符串很小） |
| 5k 条×~800B 共享串 | 5,000 | — | 0.19 s | 1 MB | 2 MB | 24 MB | 3 MB，退出后 0 残留 |

复跑：

```powershell
$env:OPSTOOL_XLSX_SCALE='1000000'
go test ./internal/core/datatransfer -run '^TestXLSXSharedScaleMeasurement$' -count=1 -v
go test ./internal/core/datatransfer -run '^TestXLSXSharedStringsSpillToDisk$' -count=1 -v
```

1M 样本使用少量重复共享字符串，因此临时文件接近 0；独立 spill 用例证明大量不同字符串会落到
临时文件且堆保持有界。

## M3 · 双驱动真库验收

Core 矩阵：

```powershell
$env:OPSTOOL_MSSQL_LIVE='1'; $env:OPSTOOL_MSSQL_ALLOW_FIXTURE='1'
go test ./internal/adapters/mssql -run '^TestLiveImport' -count=1 -v
$env:OPSTOOL_PG_LIVE='1'
go test -tags live ./internal/adapters/postgres -run '^TestLiveImport' -count=1 -v
```

结果：SQL Server LocalDB 与 PostgreSQL 15 两个套件均 PASS（事务边界 + 验收矩阵）。

主线实际接线（真实 `runImport`）：

```powershell
$env:OPSTOOL_UI_IMPORT_LIVE='1'
go test ./cmd/opstool -run 'TestLiveUIImport(Postgres|MSSQL)' -count=1 -v
```

结果：两者 PASS；均从真实向导入口 `startWizardImport` 走 Preflight→Confirm→RunImport。
每个驱动实际覆盖：新建、追加（保留旧行）、清空重导、清空后主键冲突失败（旧数据仍在，终态为失败）。
独立 SQL 回读：
- PostgreSQL：新建 `2/甲,乙`；追加 `3/old,甲,乙`；清空重导 `1/新`；失败后 `1/old`。
- SQL Server LocalDB：新建 `2/甲,乙`；追加 `3/old,甲,乙`；清空重导 `1/新`；失败后 `1/old`。
UI 状态机另用 fake backend 覆盖取消（`[已取消] 已回滚`）与源文件在预检后变化（拒绝进入
RunImport）；目标表结构漂移由 Core 的 `ValidateTable` 与真库矩阵覆盖。
清理检查：LocalDB 实例与临时 PostgreSQL 数据目录均删除。

日志：`artifacts/phase-closeout/m3/`。

## M4 · 搜索定位与结果列排序

- 列头菜单升序/降序启用，走现有 `viewState.sortKey/sortAsc + updateResultOrder` 路径，
  保持筛选、分页、选中/单元格与导出顺序；不重跑 SQL、不改写快照。
- 搜索命中按限定身份解析 schema/table/column：已加载节点直接打开；未加载对象按
  database → schema → 分类 → 分页逐级加载，必要时继续翻页，找到后展开、选中并调整侧栏滚动；
  表/视图打开详情，列打开所属表并选中列节点，源码命中继续定位关键字。
- 搜索结果新增 `database_name/schema_name/object_name/parent_name/object_id` 并用于精确匹配；\n  同名跨 schema/重载可按 OID 区分，带点名称不再依赖限定名拆分。\n- 已用分页夹具验证 `table_50`（第二页）可被定位并选中。
- 已知未闭环：侧栏滚动为按行高近似，极端长树/折叠状态需要像素级校正；MySQL/Oracle
  搜索仍只有限定名回退，没有独立的父对象身份列；16 项 `091d0c9f` 基线 UI/网格/焦点
  测试未修复。

## M5 · 门禁与产物

- `go test ./... -count=1`：退出码 1；16 项 `091d0c9f` 基线已有失败（Day26/Day28、N30、
  V4 分页、V33 焦点、V34 UIA、顶栏/长标签等），已在 091d0c9f 独立工作树重跑同一组用例复现；
  本次 Core 集成、向导、XLSX 与搜索/排序改动未新增失败。
- `go test ./internal/... -count=1`：全部通过。
- 门禁包：`datatransfer`、`mssql`、`postgres`、`browse`、`result`、`exec` 全部通过。
- `go vet ./...`：0。
- 隔离真库：SQL Server LocalDB 与 PostgreSQL 15 Core 矩阵 + 主线真实 `runImport` 均通过并回读。
- 构建：`.\scripts\build.ps1 -Arch all` → 0；PE Machine：
  - `dist/OpsTool-Demo-x64.exe` `0x8664`，SHA256 `83BD8A5EB1C0A46005AA53599C248044AE271C86E552ACC914E55FAB8B98BED4`
  - `dist/OpsTool-Demo-x86.exe` `0x014C`，SHA256 `B1A3F8436A4CC2C3B40CA7D9F5C678283F635A991222835831E200E018129913`
- 双 EXE `-smoke -render gdi`：x64/386 均 exit 0。
- 合并提交：`81864861`（双亲 `091d0c9f` + `250af0b1`）。\n接线提交：`5e5fdbe6`（真实向导双驱动验收）；此前 `2335abcb` 搜索稳定身份、`0cee0593` 树定位、`8b2c8ac9` 排序/直开与证据。


## 联审修复（overlay `TestPhaseCloseoutReview`）

### 1. 确认、校验、导入消费同一份源数据
- `ExecuteImport` 在 `ValidateSource` 之后、`OpenImport` 之前，把源文件流式复制到
  `opstool-import-source-*` 临时文件，边复制边计算 SHA-256，与 `Plan.SourceFingerprint` 比较；
  不一致直接失败且 `TransactionNotStarted`。
- 导入改用只读临时副本，原路径在确认后变化不会写入未确认内容；临时文件 defer 删除，异常也清理。
- 修前：overlay 报 `tx=partial-committed committed=1 args=[[1 new]]`。
- 修后：overlay 与 `TestImportSnapshotKeepsConfirmedRowsWhenOriginalChanges`（OpenImport 时改原文件、
  首批后改原文件两种时序）均通过，只提交确认过的 `old/old2`；`TestImportSnapshotLeavesNoTempFile`
  验证零残留。

### 2. 列搜索命中保留列选中
- 列命中按 `Parent`/`ParentOID` 解析所属表打开详情，随后恢复列节点的 selected 与滚动定位；
  不再被父表详情覆盖。
- 修前：overlay 报 `selected "table" rather than "col"`；修后通过，并保留表/视图详情、源码关键词、
  编辑器执行目标独立。

### 3. 取消文案按事务终态
- `importTerminalText` 仅在 `TransactionRolledBack` 时显示“事务已回滚”；
  `TransactionNotStarted` 显示“未开始写入”；部分提交/提交未知/回滚未知分别提示部分成功或独立核对。
- 修前：overlay 报 `"[已取消] 事务已回滚"`；修后通过，并新增
  `TestImportCancelMessageMatchesTransactionState` 覆盖四种终态。

### 复验
- 三条 overlay 原样 PASS；双驱动真实向导新建/追加/清空重导/失败保旧仍 PASS，回读行数同前。
- `go test ./...` 仍仅 16 项 `091d0c9f` 基线失败；`internal/...`、定向用例、`go vet` 通过。
## 二次联审修复（overlay `TestPhaseFollowup`）

### 1. 批准绑定用户看到的预览
- 向导打开/切换工作表时记录源文件指纹（大小/修改时间/SHA-256）和导入签名（工作表、目标表、
  映射、模式、清空、写入授权）。
- 点击“开始导入”后先 Preflight；计划指纹或签名与预览绑定不一致时，只刷新预览并清除确认，
  返回“需确认”，不调用 Confirm/RunImport。
- 用户再次点击（状态未变）才确认并执行；源内容未变时一次点击即可执行。
- 修前：同表头 old→new 替换后首次点击仍完成导入；修后首击 0 次 RunImport，刷新显示 new，
  二次点击才执行。
- 签名单测覆盖换表、映射、清空、工作表；新增 `TestWizardChangedPreviewRequiresSecondApproval`。
- dd420ea9 的冻结副本机制保留：实际执行只读与确认摘要一致的只读临时副本。

### 2. 列快速匹配校验父表
- 列命中携带的 `ObjectID` 按父对象 OID 处理；快速匹配要求列名、资产、库、schema、父表名和
  `ParentOID` 同步匹配。OID 缺失时按完整归属回退，无法唯一确定则继续逐级加载或提示失败。
- 修前：只加载 `archive_orders.customer` 时选中归档列并打开归档表；修后 overlay 不选错；
  正确列已加载时稳定选中（`review-f3b12a61` 用例继续通过）。

### 二次联审验证
- `TestPhaseFollowup*` 两条 PASS；`TestPhaseCloseoutReview*` 三条历史用例继续 PASS。
- 双驱动真实向导（新建/追加/清空重导/失败保旧）复核 PASS，回读同前。
- `internal/...` 全量与定向测试通过；`go vet` 0；`go test ./...` 仅 16 项基线失败。

## 三次联审修复（overlay `TestPhaseThirdReview`）

实现提交：`77045f30`（`Bind import approval to the full target; match PostgreSQL catalog case`）。

### 1. 导入批准绑定完整目标
- 预览签名新增资产 ID/名称、环境、驱动、主机、端口、数据库、凭据引用、显式
  `ConnectUser`、TLS 模式；保留源指纹、工作表、表头、映射、模式、清空与写入授权。
  签名只含引用与身份字段，不含凭据值。
- `runImport` 在启动后台任务前冻结一份 `core.Target`；凭据解析、Preflight、Confirm、
  ValidateTarget/Source/Table/Confirmation 与 RunImport 全部复用该快照。
- 目标变化时首次点击只刷新预览/计划并清除 `wizardConfirm`，展示新目标，不调用
  Confirm 或 RunImport；用户再次点击才执行。向导第 3 步显示当前目标。
- 修前：同资产换主机后旧批准直接 `RunImport` 一次并提交 1 行。修后：失效点击
  `RunImport` 0 次；重新批准后 1 次，且计划目标为新主机。
- 等价回归覆盖换主机、换数据库、换凭据引用、同名表换 schema 的清空批准隔离，以及
  运行中资产被修改仍使用冻结快照。

### 2. PostgreSQL 列搜索按目录实际名称精确匹配
- 缺少父 OID 时，数据库、schema、父对象和列名均使用目录返回的实际名称精确比较；
  已加载节点快速匹配与逐级分页加载共用同一规则。
- 有 OID 时优先按对象身份匹配；OID 不匹配不再回退到同名对象。SQL Server 保留原有
  OID 与大小写不敏感目录语义。
- 只有 `public.orders.customer` 时搜索 `public."Orders".customer` 不选错、不打开错表，
  明确提示未找到；两张表都加载时命中 `Orders` 的列与父表；跨 schema 同名对象按 schema
  区分；分页到第二页后正确选中列并保留列选中/滚动；父对象为视图时打开视图详情。
- 修复逐级加载路径此前无条件回选父表的问题，列命中后不再跳回父表。

### 三次联审验证
- 2 条新 overlay 原样 PASS；前两轮 5 条联审用例继续 PASS。
- 等价回归：`TestWizardChangedHostRequiresSecondApprovalAndRunsOnce`、
  `TestWizardChangedDatabaseOrCredentialRequiresNewApproval`、
  `TestWizardClearApprovalDoesNotCrossSchemaForSameTable`、
  `TestImportRunUsesOneTargetSnapshot`、`TestPostgreSQLColumnSearch*`。
- `go test ./internal/...` 通过；`go vet ./...` 0；`go test ./...` 仅 16 项
  `091d0c9f` 基线失败，无新增。
- 双驱动真实向导复核 PASS，回读：新建 `2/甲,乙`；追加 `3/old,甲,乙`；
  清空重导 `1/新`；失败保旧 `1/old`。
- 产物：`OpsTool-Demo-x64.exe` SHA256 `0E208DF0...79B403`；`OpsTool-Demo-x86.exe`
  SHA256 `EDB1C4D1...DB4C4C`；双产物 `-smoke -render gdi` exit 0。

## 四次联审修复（overlay `TestPhaseFourthReview`）

实现提交：`31f7573c`（`Bind import approval to transaction mode and table fingerprint`）。

### 1. 生效事务模式进入批准绑定
- 预览签名新增由模式/清空/`wizardTx` 推导的**生效**事务模式；新建与清空固定完整事务，
  只有追加切换为逐批提交时才使旧批准失效。
- 刷新确认页时明确展示逐批语义：每批独立提交，取消或失败不会回滚已提交批次。
- 修前：切换后首次点击 `RunImport` 1 次，计划为 `TransactionPerBatch`。修后：失效点击
  `RunImport` 0、`Confirm` 0（`wizardConfirm=nil`）；重新确认后 1 次。
- 计划未变时保持一次点击执行（`TestRunImportUIPreflightConfirmRun`，calls=1）。

### 2. 目标表结构指纹进入批准绑定
- 新增 `wizardPreviewTableFingerprint`，保存“需确认”页展示的计划
  `TableFingerprint`；第 3 步目标行与刷新文案显示 12 位指纹。
- 后续 Preflight 若发现指纹变化，清除旧批准、刷新计划与指纹并再次提示；当次
  `Confirm` 0、`RunImport` 0。结构稳定后再次确认执行 1 次。
- 修前：Nullable 变化后 `TableFingerprint` 已变化，`RunImport` 仍 1 次。修后：第二次点击
  0 次，稳定第三次点击 1 次。
- 保留 `ExecuteImport` 在打开会话后的 `ValidateTable`，继续防守确认后到写入前的漂移。

### 四次联审验证
- 2 条新 overlay PASS；前三轮 7 条历史联审继续 PASS。
- 等价回归：`TestWizardTransactionChangeRequiresSecondApproval`、
  `TestWizardTableFingerprintChangeAfterPromptRequiresAnotherApproval`。
- `go test ./internal/...` 通过；`go vet ./...` 0；`go test ./...` 仅 16 项
  `091d0c9f` 基线失败，无新增。
- 双驱动真实向导复核 PASS，回读同前。
- `scripts/build.ps1 -Arch all` 0；x64 `F44F6407...5D2405`，x86
  `CFEC4A3F...CB5E28`；双产物 `-smoke -render gdi` exit 0。
- 证据：`artifacts/phase-closeout/review/fourth-before.log`、
  `fourth-after.log`、`fourth-before-after.md`、`m3/ui-live-fourth.log`。

## 右键菜单 v28 修复

实现提交：`ab56871a`（`Fix context menu dismissal, compact layout, and stable placement`）。

1. **点击任意处单次关闭**：Scintilla 子类化在 `WM_SETFOCUS / L / R / M BUTTONDOWN /
   MOUSEWHEEL` 先调用 `closeContextMenu()` 再透传；主窗监听
   `WM_PARENTNOTIFY / WM_NCLBUTTONDOWN / WM_NCRBUTTONDOWN / WM_ACTIVATEAPP(0) /
   WM_MOVE / WM_SIZE / WM_SETFOCUS / WM_*BUTTONDOWN / WM_MOUSEWHEEL`。点击编辑器
   空白、代码、树、工具栏、结果区、标题栏和切出应用均只关闭一次，不改变落点。
2. **紧凑字体与尺寸**：菜单字体改为独立 `12px/400`、`11px/600` 标题、`10.5px/400`
   辅助文字（GDI `CreateFontW` 负高度像素单位，单次 DPI 缩放）；行高 26、标题 26、
   分组 20、分割 7、图标 13×13、容器内边距 4、Hover 内缩 4 / 圆角 5。宽度测量预留
   快捷键与 `▸` 各 20px。
3. **表菜单零空白**：`结构与分析` 五项文案/图标回归断言；新增 96/120/144/192 DPI
   像素级渲染检查，并增加文字/图标与底色相同的防透明兜底。
4. **不冲顶**：`fitMenuRect` 改为右下越界时水平翻转、垂直贴工作区底边上移，顶部
   仅钳位 8px margin；超高时按工作区高度钳位并沿用滚轮滚动。
5. **悬停不粘滞**：菜单/子菜单分别维护 `mouseTracking`，`WM_MOUSEMOVE` 调用
   `TrackMouseEvent(TME_LEAVE)`；`WM_MOUSELEAVE` 清除 hover/focus，光标在已展开
   子菜单内时保留父项高亮，完全离开级联菜单时全部清除。
6. **去冗余**：`dbo` 架构与表/视图/存储过程/函数分类菜单删除`折叠当前分支`及孤立
   分割线；顶层连接保留`收起全部连接`，空白区保留`全部折叠`。
7. **目录标题准确**：目录未加载/加载中/总数未知时仅显示纯分类名；只有已加载且
   `total > 0` 才显示 `表 · 960 个`，已加载空目录显示`表 · 空`。

验证：新增 `TestMenuCompactMetricsAndFitsWorkArea`、`TestCategoryMenuHeaderLoadStates`、
`TestTableStructureMenuItemsComplete`、`TestSchemaAndCategoryMenusDropCollapseSubtree`、
`TestMenuHoverClearsWithoutStickyState`、`TestClosesContextMenuOnNativeInput` 及
editor `TestDismissesNativeMenuMessages`。全量 `go test ./...` 仍仅 16 项
`091d0c9f` 基线失败；`go vet ./...` 0；amd64/386 构建与双冒烟通过。截图：
`artifacts/phase-closeout/menu-v28/menu-{light,dark}.png`。

## 窗控按钮 v29 重构

实现提交：`f0e48d1d`（`Align window caption buttons with native edge layout`）。

- **贴边三连块**：单键 46×（52-1）逻辑像素，关闭 `Right=clientW`、`Top=0`，三键
  0 缝隙、底部留 1px 分割线。`|` 分隔线位于最小化左侧 8px（1×16），左侧工具再
  留 8px。
- **悬停/按下**：直角铺满；最小化/最大化浅色 6%/10%、暗色 8%/13% 叠色；关闭
  `#E81123`/`#C50F1F`，图标白色。文字/图标常态为 `#374151` / `#CBD5E1`。
  `WM_MOUSELEAVE` 与 `WM_CAPTURECHANGED` 清理 hover/pressed。
- **图标**：按钮内 10×10 像素（DPI 缩放）；最小化为整数像素横线；最大化单线空心
  方框；最大化态由 `IsZoomed` 实时切换为双叠框还原图标；关闭两条抗锯齿对角线。
- **命中**：`WM_NCHITTEST` 先判定三键完整矩形并返回 `HTCLIENT`，`(clientW-1,0)`
  不再落入 `HTTOPRIGHT`；最大化禁用缩放热区。无边框窗口最大化客户区右缘即窗口
  工作区右缘。
- **测试**：新增 `TestWindowCaptionGeometryAndHitAtRightEdge`、
  `TestWindowCaptionGlyphFollowsZoomState`、`TestWindowCaptionHoverAndPressedPixels`、
  `TestWindowCaptionDarkThemeAndPressedMinMax`；更新窗控几何/边框热区回归。
- 全量 `go test ./...` 仍仅 16 项 `091d0c9f` 基线失败；`go vet ./...` 0；amd64/386
  构建与双冒烟通过。截图：`artifacts/phase-closeout/window-controls-v29/`。

## 弹出浮层首帧 v30 修复

实现提交：`b6b5d446`（`Render popup first frame offscreen before showing`）。

- **先离屏完稿再显窗**：新增 `popupRenderOffscreen`，在隐藏 HWND 上先建立与
  目标尺寸一致的 32bpp Top-Down DIB 并完成整帧绘制；`popupShowFirstFrame`
  用 `SetWindowPos(SWP_SHOWWINDOW|SWP_NOREDRAW)` 定位显示，随即
  `RedrawWindow(RDW_INVALIDATE|RDW_UPDATENOW|RDW_NOERASE)` 同步提交首帧。
  工具下拉、标签溢出、主题下拉、右键 ContextMenu/子菜单、Completion、Confirm
  全部接入。交互浮层需要键盘焦点时激活窗口，Completion/Confirm 等 HUD 使用
  `SWP_NOACTIVATE`。
- **主题下拉统一自绘**：移除 `TrackPopupMenu` 原生主题菜单，改用统一 tool popup
  首帧管线和 `releaseAllPopupBuffers`；主题切换后所有旧主题离屏位图立即丢弃。
- **DWM 过渡关闭**：新增延迟加载 `disableWindowTransitions`，对每个弹出 HWND
  设置 `DWMWA_TRANSITIONS_FORCEDISABLED=3, BOOL(1)`；无 DWM/精简 Win7 静默跳过。
- **背景刷与擦除**：菜单/下拉/Completion/Confirm 的 `WNDCLASSEX.HbrBackground`
  明确为 `0`，`WM_ERASEBKGND` 全部返回 `1`；未使用 `CS_DROPSHADOW`/`AnimateWindow`。
- **Alpha 与文字**：32bpp DIB 初始清为 `ARGB(0,0,0,0)`，绘制后统一置
  `popupOpaqueSourceAlpha=255`；GDI+ Graphics 设置
  `TextRenderingHintAntiAliasGridFit`。本实现走 WS_POPUP + `BitBlt` 路径，
  未使用 `UpdateLayeredWindow`，因此没有半透明首帧。
- **测试**：`TestPopupFirstFrameRendersBeforeShow` 校验先绘制再显窗、DIB Alpha
  全 255、主题切换释放缓存；`TestDisableWindowTransitionsSafeWithoutDWM` 校验
  无 DWM 安全降级；`TestD2ThemePopupItemsUseSharedPopup` 校验主题项标记。
  全量 `go test ./...` 仍仅 16 项 `091d0c9f` 基线失败；`go vet ./...` 0；
  amd64/386 构建与双冒烟通过。

## 主题原子切换 v31 修复

实现提交：`75712bff`（`Apply themes atomically across chrome and Scintilla`）。

- 新增唯一入口 `ApplyThemeAtomic(ThemeMode)` / `setNativeTheme` 包装：
  - 同主题短路；
  - 先静默关闭主题下拉、ContextMenu/子菜单、工具栏下拉、补全框与 Confirm；
  - `WM_SETREDRAW(0)` 冻结主窗，`defer` 保证恢复；
  - 一次性切换 `app.theme` / `painter.theme`、释放图标与浮层缓存、标记
    titleBar/explorerTree/tabBar/emptyState/resultGrid/rightDrawer/statusBar 全部脏；
  - 同步所有已有的 Scintilla（含后台缓存 Pane）完整换肤；
  - 更新原生编辑框背景刷、DWM immersive dark mode；
  - 恢复 `WM_SETREDRAW(1)` 后单次
    `RedrawWindow(RDW_INVALIDATE|RDW_ALLCHILDREN|RDW_UPDATENOW|RDW_NOERASE)`。
- 主窗口/弹窗/Modal `HbrBackground=0`，主窗与 Scintilla `WM_ERASEBKGND` 返回 1；
  主窗新增 `WS_CLIPSIBLINGS`（原已有 `WS_CLIPCHILDREN`）。
- Scintilla `ApplyTheme` 增加 `SCI_SETREDRAW` 包夹、`SCI_SETBUFFEREDDRAW`、
  `SCI_SETPHASESDRAW(SC_PHASES_TWO)`；严格先 `STYLE_DEFAULT` 后
  `STYLE_CLEARALL`，覆盖 SQL 词法/行号/缩进线/括号/选区/光标/当前行/空白点，
  并设置折叠边距与 25–31 折叠标记色，最后 `SCI_COLOURISE`。
- 通过延迟加载 UxTheme 设置 `"DarkMode_Explorer"`/`"Explorer"`，延迟加载 DWM
  依次尝试属性 20/19；Win7/无 DWM 静默降级。
- 新增 `TestApplyThemeAtomicShortCircuitAndDirty`、
  `TestApplyThemeAtomicFreezeAndRedrawOrder`、`TestMainWindowClipsChildrenAndSiblings`、
  editor `TestApplyThemeBufferedTwoPhaseOrder`。
- 全量 `go test ./...` 仍仅 16 项 `091d0c9f` 基线失败；`go vet ./...` 0；
  amd64/386 构建与双冒烟通过。

## Scintilla 细滚动条 v32

实现提交：`83f81ceb`（`Replace native Scintilla scrollbars with themed slim controls`）。

- Scintilla 初始化发送 `SCI_SETVSCROLLBAR(0)` / `SCI_SETHSCROLLBAR(0)`，开启
  `SCI_SETSCROLLWIDTHTRACKING`，原生亮色滚动条彻底关闭。
- 新增 `OpsToolSlimScrollV1` 非分层 `WS_CHILD` 轨道窗口（`HbrBackground=0`，
  `WM_ERASEBKGND=1`，内存 DIB 双缓冲），每标签创建垂直/水平/右下角三块；
  编辑器区域按 `trackSize=10` 切成 `sci + vBar + hBar + corner`，用
  `BeginDeferWindowPos/DeferWindowPos/EndDeferWindowPos` 同步定位。
- 轨道底色与 Scintilla `STYLE_DEFAULT` 背景一致（浅 `#FFFFFF` / 暗 `#12171E`）；
  滑块常态 `6px`、悬停/拖拽 `8px`，胶囊圆角、最小长度 `28px`，颜色按
  Light/Dark 的 25/45/65% 与 28/48/68% 叠色。
- 滑条不调用 `SetFocus`；`WM_LBUTTONDOWN` 命中滑块或轨道后 `SetCapture` 拖动，
  `WM_LBUTTONUP`/`WM_CAPTURECHANGED` 释放；`WM_MOUSELEAVE` 恢复 6px；
  滚轮/横向滚轮转发给 Scintilla。
- `syncScintillaScrollbars` 按 `SCI_GETLINECOUNT / VISIBLEFROMDOCLINE /
  WRAPCOUNT / LINESONSCREEN / GETFIRSTVISIBLELINE / GETENDATLASTLINE` 与
  margin/scrollwidth/xoffset 计算；反向写 `SCI_SETFIRSTVISIBLELINE` /
  `SCI_SETXOFFSET`。并在 `SCN_UPDATEUI/MODIFIED/ZOOM`、编辑器 `WM_SIZE`、
  滚轮后同步，只有 `(pos,maxPos,page)` 变化才重绘。
- Scintilla 子类补齐 Shift+滚轮水平滚动；`WM_ERASEBKGND` 返回 1。
- `ApplyThemeAtomic` 标脏并随 `RDW_ALLCHILDREN` 同步换肤；空态/切标签/销毁时
  与 Pane 同步显示/隐藏/销毁轨道窗口，右下角无白块。
- 新增 `TestCalcThumbGeometryBounds`、`TestDragOffsetToPos`、
  `TestSlimScrollbarsAttachResizeAndVisibility`、editor
  `TestVerticalScrollMaxHonorsEndAtLastLine`、`TestConfigureHidesNativeScrollbars`。
- 全量 `go test ./...` 仍仅 16 项 `091d0c9f` 基线失败；`go vet ./...` 0；
  amd64/386 构建与双冒烟通过。

## 共享 SlimScrollBarCore 与结果集 v33

实现提交：`00529e55`（`Unify result grid scrolling on shared slim scroll core`）。

- 新增 `SlimScrollBarCore`：`int64` 视口/内容/位置模型、`SetMetrics`、`HitTest`、
  `OnMouseDown/Move/Up/Leave`、`Draw`；统一 `track=scale(10)`、`thumb=scale(6)`、
  悬停/拖拽 `scale(8)`、`minThumb=scale(28)`、胶囊圆角及 Light/Dark RGBA 叠色。
- Scintilla 保留薄 `SlimScrollBarWindow` 外壳；结果集直接持有
  `gridVBar/gridHBar *SlimScrollBarCore`，在表格同一离屏 DC 内绘制。
- 结果表格几何固定为：
  - `dataViewW = gridW - frozenW - 10`
  - `dataViewH = gridH - headerH - 10`
  - 纵向轨道不覆盖表头；横向轨道底部通栏；右下角用 `surface` 填平。
- 横向 `contentW` 只累计数据列宽，严格排除冻结 `#` 列；纵向 `contentH` 为
  `rows*rowH`。新结果集重置 `scrollX/scrollY=0`；列宽/窗口变化即时重算并钳位。
- 事件优先级：`WM_LBUTTONDOWN` 先消费滚动条，再进入单元格/框选；轨道/滑块
  右键与 `WM_CONTEXTMENU` 直接忽略；拖动仅走 `gridDragBar`，松手/捕获变化释放。
- 单元格命中矩形已裁剪到数据视口，滚动条轨道不再是 cell hit；保留
  `grid-vscroll/grid-hscroll` 兼容命中但不参与新交互。
- 宽表滚轮：`Shift+滚轮` 与 `WM_MOUSEHWHEEL` 横向滚动；普通滚轮纵向。
- 对象浏览器滚动条同步 `10/6→8/28` 与同一 RGBA 配色；`ApplyThemeAtomic`
  的 `resultGridDirty` 同帧重绘表格与两条滑块。
- 新增 `TestResultGridSlimScrollbarMetrics`、`TestResultGridScrollbarConsumesMouseWithoutSelection`、
  `TestSlimScrollBarCoreLargeContentAndTrackClick`、`TestSlimScrollBarCoreHiddenWhenContentFits`。
- 全量 `go test ./...` 从 16 项基线降为 15 项（`TestD4HScrollHeaderHit` 已修复），
  无新增失败；`go vet ./...` 0；amd64/386 构建与双冒烟通过。

## 清晰度与浅色对比度 v34

实现提交：`4926dee2`（`Sharpen light theme contrast, lines, icons, and tabs`）。

- 浅色 Token 压实：`Text #111827`、`Muted #4B5563`、`Text3 #6B7280`、
  `DisabledText #9CA3AF`、`Border #D8DEE9`、`BorderStrong #CBD5E1`、
  `SoftBorder #E5EAF1`；`colorToken`、`v4Palette`、`wsPalette` 三套入口同步。
- 对象树正常节点统一 `Text`（不再用 Text3 导致“伪禁用”），文件夹/表图标提升到
  `Text2`；当前库/选中仍用 Accent。工具栏禁用态改用独立 `Disabled` 色。
- 新增 `drawCrispHLine/VLine/RectBorder`：整数像素 GDI 实心矩形，无 GDI+ 抗锯齿；
  结果集表头底线、网格线、选中框边线全部改用该组 API。
- 搜索框右侧全展开/全收起改为 14×14 线性图标、26×26 热区、1.3~DPI 线宽，
  常态 `Text2`、悬停 `Text` + Surface3 胶囊；普通树/工具栏线框图标同步 `Text2`。
- SQL 标签页左侧只保留单枚指示点；右侧 18×18 槽位：
  - 干净激活态显示 `×`；
  - 非激活干净态默认隐藏，悬停显示 `×`；
  - 脏态显示唯一琥珀圆点（`#D97706` / 暗 `#F59E0B`），悬停槽位切 `×`；
  - `tabRightSlot` 保证圆点与 × 互斥。
- 浅色滚动条滑块调整为 `#475569` 30% / 50% / 68%，白底上不再近乎隐身。
- 新增 `TestLightThemeContrastThresholds`（Text ≥10:1、Muted ≥5.5:1）、
  `TestCrispLinesStayOnePixel`、`TestTabRightSlotStatesMutuallyExclusive`。
- `go vet ./...` 0；全量 `go test ./...` 仍为 15 项既有基线失败，无新增；
  amd64/386 构建与双冒烟通过。
- 补充提交 `1b04a324`：结果面板 `p.frame` 统一走 `drawCrispRectBorder`；
  等宽字体栈优先 `Cascadia Mono` / `Cascadia Code` / `Consolas`。

## 结果集滚动条回归修复 v35

实现提交：`fc279e9a`（`Fix result scrollbar drag ownership and hover clearing`）。

- 拖拽绑定 `gridDragSessionID + result snapshot + resultTab`，不再只凭全局
  `gridDragBar` 更新“当前会话”。
- `activateSession` 切标签、`closeQuerySession` 关闭标签、结果标签点击切换、
  生成执行计划切视图、`evtResult` 替换结果时，统一结束旧拖拽并释放本次捕获。
- 鼠标移动时若绑定已失效，立即 `clearGridDrag`，后续移动不写入新标签滚动位置。
- 指针移出结果区时调用 `gridScrollbarLeaveHover`：未拖拽的滑块立即从 8px 恢复
  6px 并局部重绘；拖拽中仍保持 8px。
- 新增常规回归 `TestSlimPolishReviewGridDragDoesNotCrossTabs`、
  `TestSlimPolishReviewGridHoverClearsInsideParent`，并原样通过评审 overlay。
- 相关回归通过：主题切换、Scintilla 滚动条生命周期、结果集鼠标路由、对象树滚动。
- `go vet ./...` 0；全量 `go test ./...` 仍为 15 项既有基线失败，无新增；
  amd64/386 构建与双冒烟通过。

## 右键串台修复 v36

实现提交：`596bf667`（`Route right-click menus by panel and bound explorer hit tests`）。

- 新增 `unpackPointInt16` / `packPoint16`，`WM_CONTEXTMENU` 屏幕坐标先
  `ScreenToClient`，`WM_RBUTTONUP` 客户区坐标再 `ClientToScreen`，负坐标
  多显示器可正确解包；`lParam == -1` 用当前焦点控件定位。
- 新增互斥 `routeContextMenu(clientPt, screenPt)` 与 `contextPanelAt`：
  结果表格 → 对象树数据区 → Scintilla 编辑区 → SQL 标签栏 → 右侧详情栏；
  其余缝隙/工具栏/状态栏只关闭旧菜单，绝不兜底到对象树。
- `WM_RBUTTONUP` 在 SQL 模块统一消费并 `return 0`，阻断
  `DefWindowProc → WM_CONTEXTMENU` 冒泡；`WM_CONTEXTMENU` 作为键盘/系统路径
  再走同一路由，避免重复弹窗。
- 对象树 `hitTestNode` 严格双轴校验：扣除右侧滚动条轨道，越界返回
  `HitOutside`，末行下方返回 `HitEmpty`，不钳位到尾节点；`onExplorerMouse`
  仅接受真实对象树 action，禁止用任意 cell action 伪造节点菜单。
- 结果集右键：滚动条轨道/交汇块直接消费；列头走列菜单；数据单元格走结果
  菜单并保持已有矩形选区；不再调用 `onExplorerMouse`。
- 新增 `TestUnpackPointInt16Negative`、`TestContextPanelMutualExclusion`、
  `TestExplorerHitTestRejectsOutOfBounds`、`TestRouteContextMenuResultDoesNotOpenExplorer`。
- 既有右键/主题/滚动条相关用例通过；`go vet ./...` 0；全量 `go test ./...`
  为 15 项既有基线失败，无新增；amd64/386 构建与双冒烟通过。

## 结果菜单选区与快照归属 v37

实现提交：`9677e9c7`（`Bind result context menus to selection and result snapshot`）。

- `WM_CONTEXTMENU` 键盘路径（-1 / Shift+F10 / 菜单键）现在走
  `routeContextMenuSource(..., keyboard=true)`；结果表格有焦点且已有选区时
  锚定当前选中单元格，并以 `preserveSelection=true` 打开结果菜单，不改
  `selMode/selRow/selCol/selected`。
- 鼠标在选区外右键仍保留先选中点击单元格的既有行为。
- 结果菜单与列菜单记录打开时的 `resultSnapshot + resultTab + session`；
  执行任意动作前复核，快照替换或视图切换后直接拒绝，旧菜单不能复制/查看/导出
  新结果。
- 切换标签、关闭标签、结果视图切换、`evtResult` 替换结果时主动关闭旧菜单。
- `explorerMenuState` 新增 `resultBound/result/resultTab` 归属字段。
- 新增 `TestContextRouteHandoffKeyboardPreservesGridSelection`、
  `TestContextRouteHandoffOpenMenuCannotCopyReplacementResult`、
  `TestResultMenuActionRefusesReplacedSnapshotWithoutClose`；
  原有四条右键路由测试继续通过。
- 滚动条、主题、结果集鼠标路由与对象树滚动相关用例通过；`go vet ./...` 0；
  全量 `go test ./...` 为 15 项既有基线失败，无新增；amd64/386 构建与双冒烟通过。

## 结果集滚动条坐标与宽表裁剪 v38

实现提交：`7688d3ed`（`Fix grid scrollbar drag mapping and adaptive row numbers`）。

- `SlimScrollBarCore` 统一使用表格主窗客户区绝对像素：
  - `CalcThumbRect(track)` 成为 Draw / HitTest / Drag 的唯一几何真源；
  - 拖拽映射减去 `Track.Left/Top`，修复轨道起点非 0 时按下即撞底；
  - `GrabOffset` 改为 `float64`，滑块按下保持 `Pos` 零跳动；
  - 绝对锚点 `mouse - grabOffset` 钳位后按 `usableTrack` 1:1 映射，
    超界拖出再拖回原坐标可恢复原 `Pos`；
  - 触底时 `Thumb.Bottom == Track.Bottom`，最底 `1px` 仍命中滑块。
- 主窗 `WM_NCHITTEST`：
  - 拖拽中、结果滚动条区域一律返回 `HTCLIENT`；
  - `IsZoomed` 为真时禁止边框缩放热区；
  - 普通窗口边框热区从 6px 收紧到 4px。
- 结果表列宽前缀和 `colOffsets` + 二分 `visibleColumnRange`：
  - 表头/数据行只绘制可见列；
  - 行循环仍只遍历可见 `[first,last]`；
  - 修复 171 列宽表拖拽时的全列遍历积压。
- `calcRowNumColWidth` 按最大行号位数自适应：
  - 10/999 行 42px，3601 行 50px，100000 行 66px；
  - 行号右对齐，`#` 列不再出现 `2...` / `3...`。
- 新增 `TestCalcRowNumColWidthNoTruncation`、`TestVisibleColumnRangeBinary`、
  `TestSlimCoreThumbBottomHitAndAbsoluteDrag`、`TestSlimCoreTrackClickUsesAbsoluteTrackStart`。
- 全量 `go test ./...` 仍为 15 项既有基线失败，无新增；`go vet ./...` 0；
  amd64/386 构建与双冒烟通过。

## 对象浏览器交互修复 v39

实现提交：`ce5d78a5`（`Fix empty explorer actions, menus, controls, and collapse context`）。

- 0 标签空态菜单崩溃根因：`explorerMenuChoose` 在 `currentSession()==nil` 时提前
  return，且 `server-status` 直接解引用 nil node。菜单状态新增 `sessionRef`，
  动作使用菜单打开时的对象树会话；所有动作入口增加 `defer recover` 记录堆栈 +
  Toast，且 `loadExplorer` 增加 live 服务空守卫。
- 连接/数据库菜单此前全部落入 `s==nil` 早退；修复后 `new-query`、
  `server-status/process-list/tablespace`、`refresh`、`edit-connection`、
  `copy-address`、`run-sql-file`、`export-schema` 等按真实节点/资产执行。
- 菜单点击保持「取回调 → 关闭父/子级联 → 执行」顺序；修复
  `explorerSubChoose` 关闭后回写 items 的复活问题；`openExplorerSubmenu`
  自行确保菜单类已注册。
- `sql-obj-search` 重新接入 dispatch，点击搜索框即聚焦并接收
  `WM_CHAR`/IME；过滤防抖 320ms 调整为 200ms。
- 0 标签空态补齐顶部刷新、全部展开/收起、收藏/历史/对象页签动作。
- 新增 `explorerPanelRects` 单一布局结构，Paint 的标题/搜索/展开收起按钮
  改为直接消费该结构；树区严格位于搜索栏与底栏之间。
- 折叠节点不再调用 `v4SelectNode`/`rememberNodeContext`：空态与有标签态均只改
  `node.open`，`explorerCtx`/默认库保持不变。
- 新增 `TestExplorerPanelRectsDoNotOverlap`、
  `TestExplorerEmptyMenuNewQueryAndControls`、`TestExplorerSubmenuChildrenAndLayout`、
  `TestExplorerEmptyServerStatusDoesNotPanic`、`TestExplorerSearchClickFocusesAndFilters`、
  `TestExplorerEmptyTopAndBottomControls`、`TestExplorerMenuClickClosesBeforeCallback`、
  `TestExplorerEmptyCollapseKeepsDefaultDatabase`。
- `go vet ./...` 0；全量 `go test ./...` 为 15 项既有基线失败，无新增；
  amd64/386 构建与双冒烟通过。

## 收藏与 SQL 历史持久化 v40

实现提交：`69a355f7`（`Add persistent favorites and SQL history stores`）。

- 新增独立零 CGO `internal/sqlstore`：
  - `FavoritesStore`：`favorites.json`，version 1、对象五元组去重、
    `IsObjectFavorited/ToggleObjectFavorite`、置顶与 `max(LastUsed,Updated,Created)` 排序、
    tmp + Sync + Rename 原子写。
  - `SQLHistoryStore`：`sql_history.jsonl` 追加、坏行跳过、64KB 截断标记、
    2500→2000 原子压缩、删除/清空重写。
- 启动时 `loadSQLStores` 加载收藏与历史，并回填各会话历史视图。
- 对象树收藏切换写入 Store；工具栏「保存片段」在写本地 `.sql` 的同时写入
  `FavoriteKindSnippet`；历史执行入口写入 JSONL。
- 收藏页签改为读取持久化对象节点 + SQL 片段，片段行支持置顶/标题/方言预览；
  点击片段在 0 标签新建标签、有标签时按光标插入。
- 历史双击改为新建干净标签回填，不自动执行；不修改当前标签绑定。
- `insertIntoEditor` 改为 `Selection + UndoGroup(ReplaceRange)`，插入不覆盖全文，
  Ctrl+Z 单步撤回。
- 搜索框在对象/收藏/历史三页签动态占位符；三页签各自保存/恢复搜索词；
  收藏/历史仅本地过滤，不再误触发对象远端搜索。
- 新增 `internal/sqlstore` 测试：原子持久化/去重/排序、JSONL 坏行、64KB 截断、
  2500→2000 压缩与清空；应用侧新增收藏/历史落盘回归。
- `go vet ./...` 0；全量 `go test ./...` 为 15 项既有基线失败，无新增；
  amd64/386 构建与双冒烟通过。

## 残余风险与未闭环

1. 侧栏滚动为按行高近似；极端长树、折叠与高 DPI 下仍需像素级校正。
2. MySQL/Oracle 搜索仍只有限定名回退，没有独立的父对象身份列。
3. 1M XLSX 样本使用少量重复共享字符串；大量不同字符串的 1M 规模未跑（5k×800B 已证明落盘）。
4. 16 项 `091d0c9f` 基线测试未修复，保持基线结论。
