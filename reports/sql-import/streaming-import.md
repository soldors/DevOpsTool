# 流式导入与搜索命中定位（DeepSeek 交付）

工作树 `D:/Codes/DevOpsTool/.cache/sql-editor-review`，分支 `main`。

## 交付内容

### 1. 真正的流式导入（CSV/XLSX）
- 新增 `internal/core/datatransfer/import.go`：`ImportStream(ctx, execer, options, rows)` 以回调逐行拉取，
  只在内存保留当前批次；`rows` 返回即结束。批次大小按 `BatchRowsForParams` 自动收敛，避免 SQL Server
  2100 参数上限。
- 事务内每批使用保存点：成功 `RELEASE`；`ContinueOnError` 时回滚到批次保存点后逐行重试，
  既定位坏行，也避免 PostgreSQL 因一条坏行进入 aborted 事务拖垮后续批次。
- 每个坏行通过 `RowError(line, err)` 回报源文件行号；`ImportRows` 保留为整片行的兼容包装。
- MSSQL/PostgreSQL 适配器新增 `ImportRowsStream`，`ImportRows` 复用同一路径；分页批次、NULL、引号/
  方括号转义与既有行为一致。

### 2. 预览与向导不再整表读入
- `datatransfer.PreviewImport(path, sheet, 50)` 统一 CSV/XLSX 预览；`ImportCSVFile` 在凑满 50 行后
  立即停止（含文件尾部损坏也不影响预览）。
- 新增 `OpenCSVStream`：探测编码/分隔符，GB18030 用 `transform.NewReader` 流式解码，不再
  `os.ReadFile` 整个文件。
- 导入向导只持有前 50 行预览；点“开始导入”后由 `StreamCSV`/`StreamXLSX` 逐行映射并交给适配器。
- 追加模式映射修正：从“表 → 列分组 → 列”读取已加载列；切换 XLSX 工作表后重新建立映射，
  不再沿用上一张表的索引。
- 进度日志按 5000 行节流；坏行日志最多 100 条，避免百万行导入撑爆界面。CSV 编码/分隔符显示在
  向导第一步。

### 3. 搜索源码命中行定位
- 全局搜索命中携带关键字；打开源码定义后在新 Scintilla 缓冲区中选中首个匹配，
  `SetSelection` 同时把命中行滚入视野。
- 定义为空、加载失败或切换到其他对象时清除待定位关键字，避免串到别的对象。

### 4. 回归测试基线修正
- `TestWorkbenchStartsWithoutExampleData` 仍按“冷启动 1 个空白标签”断言，与 18e5e810 的 0 标签
  空态冲突；改为断言 0 标签、无会话，再由“新建查询”验证空白标签。

## 验证

- 新增单测：`datatransfer`（批次/保存点/逐行重试/aborted 事务恢复/参数上限/占位符/预览截断/
  GB18030 流式读取）、`cmd/opstool`（列分组映射、追加映射、切换工作表、命中行选中）。
- `go test ./... -count=1`：命令退出码 1；仅剩 17 项基线 79b219c1 已存在的 UI/网格/焦点用例债，
  已用独立工作树在 79b219c1 抽样复现（`TestDay28ResultCopyMouseIdentity`、
  `TestV33CatalogSameNameTableAndView`、`TestV34UIAObjectDetailLabel`、
  `TestV4ResultPaginationUsesVisibleRows`、`TestDay26ResultShortcutRespectsFocus` 等），
  与本次导入/搜索改动无关；同时修复了对象树左键双击被菜单分支吞掉的回归（双击关系节点现在会打开只读预览，`TestSQLExplorerSidebarPagingSearchAndIsolation` 已转绿）。本次修复了其中因 18e5e810 改成 0 标签空态而失配的
  `TestWorkbenchStartsWithoutExampleData`。
- 定向新增用例：`go test ./internal/core/datatransfer ./cmd/opstool -run
  'TestImportStream|TestBuildInsertSQL|TestPreviewImport|TestImportCSVFile|TestOpenCSVStream|TestWizard|TestResetWizard|TestRevealPendingFind|TestWorkbenchStartsWithoutExampleData'`
  → ok。
- `go vet ./...` → 0。
- `go build ./...`（amd64/386）→ 0；`.\scripts\build.ps1 -Arch all` 产物：
  - `D:\Codes\DevOpsTool\.cache\sql-editor-review\dist\OpsTool-Demo-x64.exe`
    SHA256 `378BFAF63044A2CB95BD8D23E29C0D69C5F3BE0B8AF18B58F9EFB3B17BD113D6`
  - `D:\Codes\DevOpsTool\.cache\sql-editor-review\dist\OpsTool-Demo-x86.exe`
- `OpsTool-Demo-x64.exe -smoke -render gdi` → exit 0。

## 边界与未验证

- 未连接真实 PostgreSQL/SQL Server 执行导入；保存点与逐行重试由 fake execer 覆盖，真库行为
  仍需一次只读/测试库实测（尤其 SQL Server 语句级错误后的 XACT_STATE）。
- XLSX 的 `sharedStrings.xml` 仍由解析器整体载入；行数据已流式，内存上界为“共享字符串表 + 批次”。
- 未做 100 万行压测；CSV 路径内存只与批次相关。
