# D1 · 对象树分页、搜索与局部刷新 · RESULT

Status: PARTIAL

Evidence: LOOPBACK|checks/D1-loopback-catalog.log
Evidence: INJECT|checks/D1-paging-search-refresh-tests.log
Evidence: LOCAL|shots/D1-object-tree.png

## 结论

- 对象树分页的**底层真库行为**（回环 PostgreSQL 61 表分页、越界空页、总数不漂移）以 LOOPBACK 实测 PASS；分页回退夹取、局部刷新去重且**执行目标不变**、中文名搜索过滤、**分页期间切执行目标后旧 BrowseID 迟到响应被丢弃** 以 INJECT 实测 PASS。
- 真实**前台对象树的展开/翻页/中文检索/收起/刷新本层**需要独占授权前台进行实际鼠标+键盘操作；本机与 GLM 共用桌面、未取得独占授权，故该前台路径 **PARTIAL**（不臆造前台动作）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。
- 回环：嵌入式 PostgreSQL 16（`OPSTOOL_PG_LIVE=1`），`live_schema` 60 表 + servers = 61 条目 > 一页（catalogPageSize=6）。
- 桌面：OpenInputDesktop 可访问但无独占授权（与 GLM 共用）。

## 已验（分层）

1. LOOPBACK（`checks/D1-loopback-catalog.log`）：`TestLiveLoopbackCatalogPaging` PASS（8.34s）——真库 60 表分页遍历合计 61、total 无漂移、offset=500 越界为空。只读目标，合成数据。
2. INJECT（`checks/D1-paging-search-refresh-tests.log`，6 PASS）：
   - `TestD1PagingRefreshKeepsExecTargetAndClamps`：末页回退夹取（total 14, offset 96→12）；空集→0；局部刷新空闲可发起、在途去重；`refreshCatalogLevel` 不改 `assetID/browse`（执行目标/浏览上下文冻结）。
   - `TestD1SearchFilterChineseAndCase`：`sqlObjObjectMatches` 中文子串、大小写不敏感、空过滤全匹配。
   - `TestD1LateBrowseResponseDropped`：分页期间在途 `live-2`，旧 `live-1` 迟到终态被 `onLiveBrowse` 丢弃（不覆盖 catalog.result、不清当前在途）；匹配 `live-2` 终态才应用并清在途。
   - 复用 `TestV701ClampCatalogOffset`（D422/D423 边界）、`TestV7CatalogRefreshReadsLastValidPage`（D422 末页恢复）、`TestV701RefreshDedup`（D418 去重）。
3. LOCAL（`shots/D1-object-tree.png`，1440×900）：对象树侧栏「生产环境/测试环境」、连接与 schema/表 展开结构、搜索框可见（正常入口截图）。

## 保留 / DevTools 适配（R01）

- 参考 DevTools R01：`internal/modules/sql_query/schema_refresh.go`（startNodeRefresh/resumeSchemaReexpand）、`schema_paging.go`（trimSchemaPage）、`schema_search.go`（clipSearchUpdates）。
- 本项落点：`cmd/opstool/live_catalog_windows.go`（`onLiveBrowse` 按 sessionID+BrowseID 归属、`clampCatalogOffset` 回退、`requestLiveCatalog` 冻结/去重）、`ui_v7_sql_catalogrefresh_windows.go`（`refreshCatalogLevel`/`catalogRefreshRequested`）、`ui_v6_sql_objactions_windows.go`（`sqlObjObjectMatches`）。行为与 R01 语义一致，未见需修复缺陷。

## 预期 vs 实际

- 预期：回环生成两可区分目录（≥1 超一页），实际展开/翻页/中文检索/收起/刷新本层；分页期间切执行目标并释放迟到响应；证据保留目标/请求代次、刷新前后可见对象、末页回退、执行连接未变。
- 实际：底层真库分页、回退、去重、执行目标不变、迟到丢弃均已实测；**真实前台对象树操作未取得**（缺独占授权前台）。

## 失败条件 / 缺什么

- 缺：一段**独占授权前台**（不与 GLM 共用键鼠/截图），用于真实展开/翻页到末页/按中文名检索/收起/刷新本层，并观察界面可见对象前后变化。

## 补测步骤

1. 独占会话 `dist\opstool-v15-x64.exe -live`（授权回环），展开两可区分目录（≥1 超一页）。
2. 翻页到末页→截图；随后删减 / 触发 total 变小再刷新→应回退到最后一个有效页（对比 `clampCatalogOffset`）。
3. 搜索框输入中文名→可见对象过滤；收起层→再展开→刷新本层（执行 chip/连接不变）。
4. 分页在途时切执行目标→迟到头到达→验证旧响应不覆盖新层（对比 INJECT 结论）。
5. 附截图 + 目标 ID/SessionID + 刷新前后可见对象清单。

## 命令与退出码

```
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCatalogPaging -count=1 -v   # exit 0，PASS(8.34s)
go test ./cmd/opstool/ -run 'TestD1PagingRefreshKeepsExecTargetAndClamps|TestD1SearchFilterChineseAndCase|TestD1LateBrowseResponseDropped|TestV701ClampCatalogOffset|TestV7CatalogRefreshReadsLastValidPage|TestV701RefreshDedup' -v   # exit 0，6 PASS
night_capture.ps1 -Exe dist/opstool-v15-x64.exe -Out shots/D1-object-tree.png -Module sql -Size 1440x900   # exit 0
```

## 源码改动

- 仅新增 owned 测试 `cmd/opstool/ui_v15_sql_catalogpaging_windows_test.go`（3 用例）；不改产品行为、不改共享路由。跨线入口无缺陷需建议。
