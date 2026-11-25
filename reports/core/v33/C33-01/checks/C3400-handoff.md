# C3400 包交接与外部接口影响

## 结论

C33-01 覆盖 C3351–C3400 的目录身份、分页、代次、权限、局部刷新、健康恢复、字段映射、双版本对照和资源测量。50 行最终台账见 `../PROGRESS.csv`，包报告见 `../FINAL.md` 与 `../INTEGRATION.md`。

## 外部接口影响

- `BrowseResult` 的既有字段、`Request`、`Page` 与 `Identities` 结构保持不变；旧调用方可继续消费原字段。
- `internal/core/browse/browse.go:128` 现在拒绝低于会话高水位的代次，返回 `ErrState`，防止重开后的旧代次反向覆盖当前代。
- `internal/core/browse/browse.go:190` 新增 `CancelSession`，按会话取消全部目录层；其他会话不受影响。
- 同一会话同一目录层的新请求会取消旧请求；同代不同目录层可以并行返回。刷新旧页即使迟到成功也只发布 canceled 且不带载荷，见 `internal/core/browse/browse.go:289`。
- 共享 UI 入口未修改。现有 `TestV7CatalogRefreshReadsLastValidPage` 已验证末页回退；Codex 可按需改用 `CancelSession` 收尾整个会话。

## 参考与采纳

- DevTools R01 `internal/modules/sql_query/schema_refresh.go:146` 的 `resumeSchemaReexpand` 与 `schema_refresh.go:210` 的 `startNodeRefresh`：采纳局部刷新和父路径恢复语义。
- DevTools R01 `internal/modules/sql_query/schema_paging.go:86` 的 `trimSchemaPage`：对照页边界与截断语义；OpsTool 继续使用 PostgreSQL `COUNT` 与 `LIMIT/OFFSET`，未引入参考项目的数据访问层。

## 未验条件

- 本轮未操作前台窗口、未生成截图，未在独立 Windows 目标机运行；相关结论限定为源码、内存 UI 回归和本机授权回环。
- PG15.3/PG16.3 二进制来自本机指定目录；其他机器需设置 `OPSTOOL_V33_PG15`、`OPSTOOL_V33_PG16` 并提供相同版本。
- 代码、证据和候选均留本地；未推送、合并或部署。
