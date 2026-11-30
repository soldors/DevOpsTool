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
- 已知未闭环：侧栏滚动为按行高近似，极端长树/折叠状态需要像素级校正；带点/引号标识符仍以
  `hit.Name` 为准，重载/同名跨库的稳定身份还可继续补 OID/CatalogKey。

## M5 · 门禁与产物

- `go test ./... -count=1`：退出码 1；16 项 `091d0c9f` 基线已有失败（Day26/Day28、N30、
  V4 分页、V33 焦点、V34 UIA、顶栏/长标签等），已在 091d0c9f 独立工作树重跑同一组用例复现；
  本次 Core 集成、向导、XLSX 与搜索/排序改动未新增失败。
- `go test ./internal/... -count=1`：全部通过。
- 门禁包：`datatransfer`、`mssql`、`postgres`、`browse`、`result`、`exec` 全部通过。
- `go vet ./...`：0。
- 隔离真库：SQL Server LocalDB 与 PostgreSQL 15 Core 矩阵 + 主线真实 `runImport` 均通过并回读。
- 构建：`.\scripts\build.ps1 -Arch all` → 0；PE Machine：
  - `dist/OpsTool-Demo-x64.exe` `0x8664`，SHA256 `D37F7D3880D2176369F4DDD0E8BCAFCEAA6065576556ADF384B89C22C62D4331`
  - `dist/OpsTool-Demo-x86.exe` `0x014C`，SHA256 `40AD5080CBC8E5B3497F5C0DA817ADF4D37CB2CA7D77F447C7862C3EEA458C5B`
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
- `internal/...` 全量与定向测试通过；`go vet` 0；`go test ./...` 仅 16 项基线失败。## 残余风险与未闭环

1. M4 未加载对象的逐级展开/分页定位与树滚动未实现；当前直接打开详情或提示先展开。
2. M4 带点/引号标识符、重载/同名跨库仍依赖限定名拆分与已加载节点匹配。
3. 1M XLSX 样本使用少量重复共享字符串；大量不同字符串的 1M 规模未跑（5k×800B 已证明落盘）。
4. 16 项基线测试未修复，保持基线结论。
