# Phase 1–3 收口状态（DeepSeek）

工作树 `D:/Codes/DevOpsTool/.cache/sql-editor-review`，分支 `main`。
本文件只列“尚未修改/未完成”的项；已完成项见 `reports/sql-import/streaming-import.md` 与各提交。

## 本轮补上的缺口

- 主右键菜单内容超出工作区时新增细滚动条，键盘上下移动时焦点项自动滚入可视区。
- 批量 SQL 脚本“停止”现在终止整条批次链，不再只取消当前批后继续后续批。
- SQL Server 表空间 SQL 增加 `data_mb` / `index_mb` / `unused_mb`；PostgreSQL 增加
  `data_mb` / `index_mb`。
- 扁平目录点选关系对象时打开详情抽屉（此前只记录对象名，详情不出现）。
- 修正 SQL Server 全局搜索结果里表限定名的多余空格（`schema .table`）。
- 左键双击对象树关系节点恢复只读预览；修正与 0 标签空态冲突的旧启动断言。

## 仍未修改 / 未完成

### 1. 二级子菜单没有高度钳位与滚动
主菜单已有滚动条和焦点自动滚入；二级子菜单仍按全部条目计算高度。
当屏幕工作区高度不足时，`submenuScreenRect` 只能把顶部贴到工作区上沿，底部仍会溢出屏幕，
且子菜单没有滚轮处理。证据：`cmd/opstool/explorer_menu_popup_windows.go` 的
`openExplorerSubmenu`、`submenuScreenRect`、`paintExplorerSubmenu`。

### 2. 搜索命中导航只覆盖“树里已加载”的对象
`openDependencyTarget` 遍历 `s.explorer.nodes` 并按对象基础名匹配，然后：
- 表/视图：打开详情；
- 其它对象：走“查看定义”。

因此：
- 未展开的表、列、过程通常不在 `nodes` 里，只会提示“对象不在当前已加载的树中”；
- 列命中会走定义查询，列没有定义时只得到空提示；
- 同 schema 同名的表/视图/列按基础名取第一个，不能按 `Qualified` 精确区分；
- 不会展开并滚动对象树到命中节点。

这是 Phase 2“搜索结果命中对象定位”仍未闭环的部分，入口在
`cmd/opstool/interaction_windows.go` 的 `openDependencyTarget`。

### 3. XLSX 共享字符串仍整表载入
行数据已流式（`ImportStream` 只保留批次），但 `StreamXLSX` 仍把
`xl/sharedStrings.xml` 一次读入内存；大表/大量不同字符串时内存上界是“共享字符串表 + 批次”。
CSV 路径已无此问题。未做 100 万行 XLSX 压测。

### 4. 真实库导入未实测
批量/保存点/逐行重试由 fake execer 覆盖；尚未在真实 PostgreSQL、SQL Server 上执行导入，
SQL Server 语句级错误后的 `XACT_STATE` 行为、约束错误下的逐行恢复仍需一次测试库实测。

### 5. 结果区右键只提供 CSV 导出
结果集右键菜单只有“导出当前结果为 CSV”；XLSX / INSERT 导出入口在表节点的“导出数据”子菜单
（以及表数据导出对话框）。若要求结果网格本身也能直接导出 XLSX/INSERT，这仍是缺口。

### 6. 结果列排序入口仍是禁用占位
列头菜单的“按该列升序/降序排序”标注“即将支持”并保持 `disabled`。
不属于本次 Phase 1–3 的明确条目，但仍是可见的未完成入口。

### 7. 旧 `importCSV` 整表读入路径残留
`cmd/opstool/explorer_phase2_windows.go` 的 `importCSV` 仍用 `ReadAll` 一次读完整 CSV。
当前已无调用（导入统一走 `importData` 向导），属于死代码清理项，不影响运行路径。

### 8. 基线遗留测试
`go test ./... -count=1` 仍有 16 项失败，均为 `79b219c1` 基线已有的网格/焦点/UIA/顶栏用例债，
与本次改动无关；已在基线工作树抽样复现。典型：
`TestDay26ResultShortcutRespectsFocus`、`TestDay28ResultCopyMouseIdentity`、
`TestV4ResultPaginationUsesVisibleRows`、`TestV34UIAObjectDetailLabel`、
`TestV33SessionStableFocusRestore`、`TestTopBarModuleLabelsRenderInFull`。

## 验证

- 定向用例全部通过：`TestV33CatalogSameNameTableAndView`、`TestV29Batch*`、
  `TestV23MenuFocusAutoScrollsIntoView`、`TestV21Menu*`、`TestTableSpaceSQLSplitsDataIndexUnused`、
  `TestSearchSQLMSSQLQualifiedNameHasNoSpace`，以及导入/搜索命中定位用例。
- `go vet ./...` → 0。
- `go build ./...`（amd64/386）→ 0；GDI 冒烟 exit 0。
- 最终 EXE：`dist/OpsTool-Demo-x64.exe`
  SHA256 `FF90B29E455695480572EFE57BDF31E85CF4F590AD08220AD9DE38FC86A1048C`，
  构建时间 2026-11-30 12:45:10。
