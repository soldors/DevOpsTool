# V701 · SQL 对象树局部刷新与分页恢复 · FINAL（D411–D440）

## 摘要

- 工作树：`…\long-run-v7\deepseek-ui`，分支 `v7-deepseek`；起始 `v7-V701-start` = `b6aea55`（= `v7-ui-baseline`）
- 结论：30 轮，PASS 28 / PARTIAL 2（D420 真实 PG 回环、D435 授权 live 库）/ BLOCKED 0。

## 参考出处与采纳（R01）

- DevTools 已核对提交 `8970b93`：
  - `internal/modules/sql_query/schema_refresh.go` 的 `startNodeRefresh` / `resumeSchemaReexpand`：**采纳**「只刷新当前这一层、不换根、保留兄弟在途结果、丢弃该层下的重展开、清搜索标记」的思想。
  - `internal/modules/sql_query/schema_paging.go` 的 `trimSchemaPage` / 分页窗口：**采纳**「按页起始夹紧」→ 落点为 OpsTool `clampCatalogOffset`（数据减少回退到最后一个有效页）。
  - `internal/modules/sql_query/schema_search.go` 的 `clipSearchUpdates`：**参考**「搜索命中裁剪/明确截断」→ 落点为 `paintLiveCatalog`「本页无匹配对象 + 下一页显示总数」。
- 适配差异：OpsTool 的 catalog 是**单层**（`session.catalog.req` 表示当前 Kind/DB/Schema + `core.Paging`），无 `SchemaNode` 树与 `reexpand` 集合；故「层叠恢复」在 OpsTool 退化为「当前层原位刷新 + `catalog-up` 逐层返回 + 每层独立偏移」。**舍弃**：全库搜索、DDL 管理（保持只读浏览范围，见 R01 决策）。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v7_sql_catalogrefresh_windows.go`（新增）：
  - `catalogLayerKey`／`freezeCatalogLevel`：刷新身份冻结（Kind|DB|Schema|Relation|Offset）。
  - `clampCatalogOffset(total, offset, pageSize)`：越界/数据减少回退最后有效页、整页边界、空集合归零。
  - `catalogRefreshRequested`：同层在途去重。
  - `refreshCatalogLevel(s)`：冻结→夹紧→复用 `loadLiveCatalog`，不改执行目标/结果/只读。
- `cmd/opstool/live_catalog_windows.go`（修改）：`paintLiveCatalog` 增「↻ 刷新本层」入口（在途显示忙态、「刷新本层…」）；`catalogAction` 增 `catalog-refresh`；`onLiveBrowse` 终态时按 `clampCatalogOffset` 钳制偏移。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV701` | 0 | 5 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-keyboardprobe` | 0 | PASS |

## 证据

- `shots/D411-tree-baseline.png`（对象树 1440×900@96 模拟）
- `shots/D429-compact.png`（紧凑 1000×720@96 模拟）

## 环境与待验

- 构建/单测/本机 GDI 冒烟与键盘探针已验；**模拟 DPI（96）** 截图。
- **PARTIAL**：D420（确定性真实 PostgreSQL 回环未随包提供——无授权库）；D435（live 只读目录实测需授权环境）。复现：`opstool -live` 绑定已保存 PostgreSQL → 展开对象树 → 点「↻ 刷新本层」→ 核对层级/页/选中保留；切层不串数据。
- 用户入口 `catalog-refresh` 经 `dispatch`（`interaction_windows.go`，Codex）接线；处理器直测见 INTEGRATION。
