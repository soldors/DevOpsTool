# P29 专业表格工作流

本文说明 `widget` 中专业表格的列筛选、版本化布局、受控 TSV 批量编辑与撤销重做契约。
新能力全部以增量公开类型/方法加入 `table_*_windows.go`，不改变既有 `Column`、`Table`、
`TableView`、`CellSelection`、`CellEditor` 的公开声明和既有行为。`Table.Draw` 仍然只
绘制可见页，不执行全表筛选，也不在绘制期间提交批量编辑。

## 1. 稳定键与坐标

- 行使用 `TableRows.RowKey(index)` 的非零稳定键，列使用 `Column.Key` 非零稳定键。
  可见性、排序、分页、筛选、重建和批量编辑均按稳定键身份工作，不按屏幕位置。
- 逻辑列宽为 96 DPI 的 DIP；所有绘制/命中矩形均为物理像素半开区间。筛选、布局、
  批量和历史对象本身不保存窗口句柄、画布或整表数据。

## 2. 多列筛选

```go
type ColumnFilter struct {
    Column        uint64
    Text          string
    Mode          ColumnFilterMode // FilterContains(默认) / FilterExact
    CaseSensitive bool
}
set, err := widget.CompileColumnFilters(filters)
v.ResetFiltered(src, total, set, keep, compare)
```

- `CompileColumnFilters` 校验列键非零和模式合法，并预编译（如大小写折叠）；之后可在
  每次重建/分页变化时复用同一 `ColumnFilterSet`，不在 `Draw` 中编译。
- `FilterContains` 是字面量包含；`FilterExact` 是完整相等；`CaseSensitive` 对两者生效。
  不裁剪空格，不解释通配符。
- **空值规则**：`FilterContains` 且 `Text==""` 条件视为清空/未设置，不限制行；
  `FilterExact` 且 `Text==""` 是有效条件，只匹配空字符串单元格（含原本为空或值本身
  为空的单元格）。用 `set.Clear()` 或 `CompileColumnFilters(nil)` 清空整个组合。
- 多个条件全部按 **AND** 组合，并与可选 `keep` 同时生效。
- `ResetFiltered` 复用 `TableView.Reset`：按源索引顺序过滤、稳定排序、重建索引并重置
  分页位置；`Page(offset, limit)` 之后不会重扫源，`Page(0,0)` 恢复完整过滤结果。
  `Page`/`SourceIndex`/`RowKey`/`CellText` 语义保持原样。
- 索引数组沿用 `TableView.Reset` 的容量收缩规则（空结果释放索引，低于容量 1/4 时
  精确收缩）；`keep=nil`、空条件、`compare=nil` 仍走零分配 identity 路径。
- 源在 `ResetFiltered` 期间必须稳定；行源替换、排序或过滤变化后应重建 view 并调用
  `RevalidateCells` 以按稳定键重校验选区和编辑目标。

## 3. 版本化列布局

```go
const TableLayoutVersion = 1
type TableLayout struct {
    Version int
    Columns []ColumnState // SaveColumns 的顺序/宽度/隐藏
    Frozen  int
    SortKey uint64
    SortDir int // -1 降序, 0 未排序, 1 升序
}
layout := table.SaveLayout(cols)          // 或 SaveTableLayout(cols, frozen, key, dir)
raw, _ := json.Marshal(layout)            // 序列化位置由调用方决定
err := table.RestoreLayout(src, total, cols, layout) // 或 RestoreTableLayout(cols, layout)
```

- 布局快照复用 `SaveColumns`/`RestoreColumns` 和 `ColumnState`，只包含列顺序、逻辑列宽、
  隐藏标志、冻结可见列数和单个排序指示；**不包含任何筛选词、筛选模式或业务数据**。
  默认布局文件/调用方保存逻辑不会写入筛选输入。
- `RestoreTableLayout` 先完整验证再通过克隆原子提交：版本必须为 `TableLayoutVersion`；
  列 Key 非零且不重复；宽度必须在 `[0,32767]`（复用 `RestoreColumns` 的校验）；`Frozen`
  在 `0..结果可见列数`；`SortDir` 只能为 `-1/0/1`，且 `SortKey` 与方向必须同时为零或
  同时有效。任何失败都返回 `ErrTableLayoutVersion` 或 `ErrTableLayoutInvalid` 且
  `cols` 完全不变。
- 旧列消失时忽略其状态；快照之后新增的列保留当前默认值并追加在末尾；当前列上的
  标签/MinWidth/Align/Muted 等非布局字段保留。`Sort` 在结果列上只对匹配的 SortKey
  设置一次（不存在则全部清零）；窗口整体 `Frozen` 由 `Table.RestoreLayout` 恢复。
- `Table.RestoreLayout` 在成功恢复列布局后：
  - 重新计算并钳制 `ScrollX/MaxScrollX`（水平溢出）；非水平模式清零滚动；
  - 根据 `total` 和当前 `Visible` 钳制 `Offset`；
  - 调用 `RevalidateCells` 按稳定键重校验 `CellSelection` 与活动 `CellEditor`；被隐藏/
    移除的端点列或消失的行会使对应选区/编辑目标安全失效（`EditError` 为
    `ErrCellEditTarget`），不会高亮或写回错误行；行选择键保持稳定；
  - 列布局验证失败时 `Table` 的 `Frozen/ScrollX/Offset/选区/编辑器` 全部保持原状。
- 框架不读写用户配置；调用方负责 JSON/文件/数据库的存放位置、默认布局文件路径与
  隐私策略。列的 `Sort` 只是排序指示，实际行顺序始终由调用方的数据源/`TableView`
  排序决定。

## 4. 受控矩形 TSV 粘贴和批量填值

`TableBatchEditor` 是每张表可持有的工作流对象；`History` 指向调用方拥有的每表独立
`TableHistory`，`Limits` 为输入/批量上限。

```go
type TableBatchSource interface {
    TableRows
    TableVersion() uint64
    ApplyTableBatch(version uint64, edits []TableBatchEdit) error
}
type TableBatchEdit struct {
    Row, Column uint64
    Old, New    string
}
```

- 源实现可选 `TableBatchSource` 时必须保证 `ApplyTableBatch` **原子**：版本不一致、
  旧值不匹配、重复目标或任意一行业务校验失败时不得写入任何格；全部通过后一次应用
  并递增 `TableVersion`。不支持该接口的源会被明确以 `ErrBatchUnsupported` 拒绝，
  框架绝不退化为循环调用 `CellEditor.Apply`。
- `CellEditor`/`CellSelection` 继续承担可编辑列权限和当前矩形锚点；`TableBatchEditor`
  API：
  - `PasteTSV(t, src, total, cols, text)`：立即捕获并应用。
  - `Fill(t, src, total, cols, value)`：把当前选区矩形全部填为 `value`。
  - `Capture(t, src, total, cols)` + `ApplyPaste(...req,text)` / `ApplyFill(...req,value)`：
    供异步读取（如示例的 `Window.ReadText`）使用，先捕获再在回调中应用。
  - `Undo` / `Redo`：见下一节。
- **矩形规则**：粘贴目标从当前 `CellSelection` 矩形的左上角（最小行索引、最左可见
  选中列）开始，按 TSV 的“行 × 列”尺寸向右、向下扩展；选区原有大小只提供锚点。
  越出可用行数或可见列数时返回 `ErrBatchOutOfBounds` 且不写入。隐藏列不参与目标
  列序。成功粘贴后选区扩展到新矩形；填值保持原选区矩形。
- **TSV 规则**（`ParseTableTSV`，可独立复用/测试）：
  - 字段用 Tab 分隔；末尾 Tab、连续 Tab 保留空字段；行可用 CRLF/LF/裸 CR 分隔。
    数据末尾一个记录终止符不增加空行（匹配 `CellSelection.Write` 的 CRLF 导出）。
    数据之后的额外**空行**按首行宽度补成一行全空字段（保持矩形）；空输入报
    `ErrTableTSVEmpty`。
  - 以 `"` 开头的字段是引号字段：`""` 表示一个字面量 `"`；内部 Tab、CR/LF 原样保留
    （含内嵌 CRLF），可实现导出→粘贴的精确往返。结束引号后只允许 Tab、记录分隔符
    或 EOF，否则 `ErrTableTSVQuote`；未闭合引号同错。非引号字段中的 `"` 是普通字符。
  - 必须是矩形：每行列数一致且大于零，否则 `ErrTableTSVRagged`。
  - `TableTextLimits{MaxBytes,MaxRows,MaxCols,MaxCells}` 零/负数使用默认值：
    1 MiB / 4096 行 / 256 列 / 65536 格。解析在分配/追加时即检查字节、行、列与总格数，
    超限报 `ErrTableTSVLimit`；行列乘积使用除前检查和 int64 计数的 386 安全算法，
    不会在 32 位下溢出。
- **预检与提交**：一次接受的操作按行优先顺序遍历全部目标，先验证界内、行列稳定键
  非零、`Editor.Editable` 权限和旧值读取，再在 `TableVersion` 未变时调用**恰好一次**
  `ApplyTableBatch`。任一步失败都在任何写入前返回，且只触发一次预检、不触发提交。
  业务校验由源在 `ApplyTableBatch` 中原子完成；返回 `*TableBatchError` 可携带首个
  失败目标，框架会补齐当前视图行列。
- **首批错误上下文**：`TableBatchError{Err, Target, ViewRow, ViewColumn, Message}`，
  `Unwrap` 支持 `errors.Is/As`。`Target` 是稳定行列键，`ViewRow` 是当前视图行索引，
  `ViewColumn` 是当前可见列序号（从 0 起，含隐藏列跳过）；非单元格错误为 `-1/-1`。
  失败保留选区、活动草稿、历史游标和调用方数据。
- **异步过期请求**：`Capture` 记录源身份、`TableVersion`、选区全部端点与索引、行列数、
  可见首尾/锚点行键、列顺序/宽度/隐藏/排序/冻结和编辑器指针。`ApplyPaste/ApplyFill`
  要求这些上下文和版本仍一致；排序、筛选、换源、行增删/重排、列隐藏/重排/改宽、
  冻结变化、选区变化、权限撤销或编辑器活动都会使旧请求失败（`ErrBatchStale` 或
  `ErrBatchReadOnly/ErrBatchEditing`）。窗口关闭时示例先检查 `Window.Done()`，宿主
  丢弃已投递回调，所以关闭后的异步结果不会执行。
- `Fill` 值的字节数也受 `MaxBytes` 限制；值可以是空字符串。批量操作不改变单格
  `CellEditor.Apply` 的既有调用路径与草稿/焦点错误语义。

## 5. 有界撤销与重做

```go
hist := &widget.TableHistory{MaxSteps: 32, MaxBytes: 256 << 10}
editor := &widget.TableBatchEditor{History: hist}
```

- 每个 `TableHistory` 只属于一张表，由调用方持有；不是全局单例。`MaxSteps` 默认 64，
  `MaxBytes` 默认 1 MiB；两者同时约束 `undo + redo` 的保留记录。新提交先清空 redo，
  再按字节计账追加；超出步数或字节预算时丢弃最旧记录；单条记录本身超过预算时清空
  整个历史（避免留下跳步撤销路径）。`UndoSteps/RedoSteps/CanUndo/CanRedo/Bytes` 可
  观测当前峰值；`ClearRedo` 用于非批次提交清除 redo，`Clear` 在换源/关窗时释放。
- 每条记录保存提交前版本、稳定行列键、旧值和新值；字符串通过 `strings.Clone` 与
  源/大输入缓冲脱钩（示例与框架均在构建编辑值时克隆），不会保留整表或大 TSV 输入
  的底层子串。示例把每表历史限制为 32 步 / 256 KiB。
- `Undo` 以记录的新值作为当前期望旧值应用反向编辑，`Redo` 反向还原；两者都走与
  粘贴/填充相同的界内、稳定键查找、列可见性、权限、旧值冲突校验和**一次**
  `ApplyTableBatch` 提交，使用当前 `TableVersion`（不是旧记录的版本号）。
  撤销/重做不改变选区/草稿；若目标列被隐藏/移除、行消失、权限撤销、当前值与期望
  冲突或源提交失败，返回 `TableBatchError`（通常 `ErrBatchConflict`/`ErrBatchStale`）
  且历史游标不移动、不覆盖任何新值。编辑会话活动时拒绝撤销/重做以保护原生 EDIT
  草稿；成功撤销/重做才移动记录到另一栈，且不产生新的历史条目。
- 新业务批次提交清空 redo；单格旧 `CellEditor.Apply` 路径由示例在其成功回调中清除
  redo 并递增 `TableVersion`。换源或窗口关闭时调用 `TableHistory.Clear()` 释放所有
  记录和字符串。

## 6. examples/controls 工作流

`examples/controls` 保留 100 万条虚拟工单与 P18 单元格编辑/流式导出，同时新增：

- 顶部筛选行：团队精确筛选（列键 2）、任务包含筛选（列键 4）、“区分大小写”复选框、
  “筛选”和“清空”按钮；回车或按钮触发 `CompileColumnFilters` + `ResetFiltered`，
  空输入表示清空条件，多个条件按 AND。筛选只在命令/回调中重建 `TableView`，
  `Draw` 只读取当前页。
- 工具栏/更多菜单与右键菜单：`粘贴 TSV`、`填充选区`、`撤销`、`重做`、`保存布局`、
  `恢复布局`。粘贴/填充通过 `Window.ReadText`（`readTableClipboard` 可测试接缝）
  异步取得文本，回调检查窗口生存期、请求代次和捕获请求后才调用 `ApplyPaste/ApplyFill`。
- Ctrl+Z / Ctrl+Y：仅在表格单元格模式且没有原生单元格编辑草稿时处理；原生 EDIT
  聚焦、IME 组合、浮层或模态活动时宿主优先路由，示例不会抢键。
- 布局保存/恢复通过 `encoding/json` 编解码 `widget.TableLayout`，存放在 `desk`
  内存字段 `savedLayout` 中（调用方拥有保存位置），不写用户配置文件，也不包含筛选词。
- 业务源 `desk` 实现 `TableBatchSource`：`ApplyTableBatch` 先校验所有目标的列权限、
  团队非空/状态合法/80 字上限、旧值与版本，再一次性更新 `edits` 映射；失败的
  `*widget.TableBatchError` 保持首个失败稳定目标，框架补全视图行列用于反馈。
- 示例只操作合成数据，不连接数据库、不读取真实配置/凭据/剪贴板；`TestP29` 用测试
  接缝注入合成粘贴文本并覆盖异步过期、保存/恢复、筛选 AND/清空、布局 JSON 不含敏感
  筛选词、Ctrl+Z/Y、填值与失败零写入。

## 7. 测试、基准与性能口径

- `TestP29ColumnFiltersMultiColumnCaseEmptyAndClear`、
  `TestP29FilteredViewStableSortPaginationAndKeep`：多条件 AND、包含/精确、大小写、
  空值与清空、稳定排序、分页不重扫、无效条件。
- `TestP29VersionedLayoutRoundTripAndSerialization`、
  `TestP29LayoutRestoreAtomicRejectsAndRevalidates`：JSON 往返、旧/新列、隐藏/冻结/
  排序、所有损坏快照原子失败、选区/编辑/滚动重校验。
- `TestP29ParseTSVQuotesNewlinesCRLFTrailingBlankEmptyAndLimits`：完整 TSV 语法与
  386 安全限制。
- `TestP29BatchPasteFillUndoRedoAndSelection`、
  `TestP29BatchRejectsMiddleCellZeroWritesBoundsLimitsAndUnsupported`、
  `TestP29BatchStaleRequestsAfterViewSourceSelectionAndPermissions`、`TestP29HistoryConflictsBoundsCloneAndRelease`：
  单次提交、选区扩展、中间只读零写入、边界/上限/不支持源/活动编辑拒绝、所有过期上下文、
  撤销重做冲突、步数/字节裁剪、超预算处理、字符串克隆脱钩与释放。
- `TestP29FilteredViewCtrlShiftDragTabAndSameKeySourceSwap`：过滤视图上的 Ctrl+A、
  Shift 扩展、拖拽、Tab 正反向编辑提交和同键换源后的选区/编辑器稳定键重校验。
- `TestP29MillionRowFilteredViewportAndCellTextCalls`：1,000,000 行过滤后的固定视口
  绘制只调用视口内 `RowKey/CellText`；空结果与分页同样不扫描全表；`Draw` 不执行筛选。
- `TestP29ThemesDPIFilterInputHitAndThirtyRoundHandles`、
  `TestP29ThirtyRoundOpenCloseInputAndHandles`：96/144/192 DPI × 浅深主题下过滤输入
  与单元格编辑焦点/命中/几何一致，30 轮窗口开合 GDI/USER 净增长 ≤ 0。
- `TestP29ControlsFiltersLayoutPasteHistoryAndStaleRequests`、
  `TestP29ControlsStalePasteAfterWindowCloseIsIgnored`：真实 examples/controls 宿主
  的筛选、布局 JSON、合成异步粘贴/填值、Ctrl+Z/Y、业务失败原子拒绝、过期回调与
  关窗后回调忽略。
- `BenchmarkP29FilterRebuild`（1k / 100k 源行）、`BenchmarkP29LayoutRestore`
  （8 / 256 列）、`BenchmarkP29RectValidate`（16 / 1024 格）、
  `BenchmarkP29BatchApply`（4 / 1024 格）、`BenchmarkP29UndoRedo`（4 / 1024 格，
  附 `history-bytes/op` 与 `live-history-bytes`）。基准用相同机器/架构/夹具分开记录
  Go 堆（B/op、allocs/op）与窗口测试的 GDI/USER；不使用 GC 强制统计泄漏。筛选重建的
  可复用索引沿用 `TableView` 容量策略，100k 源行基准为 0 alloc/op 量级；布局/批量
  开销随列数/格数线性增长，历史字节有界。

## 8. 限制与兼容边界

- 本任务不改变 OpsTool、host、gfx、控件绘制、既有 `Table`/`TableView` 导出字段或
  单格编辑/导出语义；`REFERENCE.md` 由既有生成器更新，禁止手改。
- 列筛选只作用于 `TableView`（调用方负责在数据/排序变化时重建并对齐当前源）；
  不自动持久化筛选条件，不把筛选词放进 `TableLayout`。`ResetFiltered` 的 `compare`
  仍由调用方提供，框架只保证稳定排序复用。
- 异步过期检测要求 `TableBatchSource.TableVersion` 随数据/视图相关变化递增；
  请传入非空指针，或包含稳定实例标识的可比较值。批量操作拒绝无法安全比较身份的源。
  填充复用一份只读值，超出历史预算的批次在复制记录前就会被排除。
- `TableBatchError.ViewColumn` 是全局可见列序号（不是相对选区的列偏移）。
- 未覆盖真实远端数据库/剪贴板、真实用户配置、Win7 实机 GUI 或 P29 以外的业务入口；
  示例导出以当前视图为准，筛选时冻结行键顺序，无筛选时继续使用虚拟序列。
