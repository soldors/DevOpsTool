# C31-01 INTEGRATION · 合并与接线说明

## Core 变更面

- `internal/adapters/postgres/catalog.go`：分页上限/默认值回填、目录权限谓词。
- `internal/core/browse/browse.go`：`BrowseResult.Identities` 与稳定键生成。
- `internal/adapters/postgres/v31_*_live_test.go`：PG15.3/PG16.3 隔离夹具与 50 轮回归。
- `internal/core/browse/browse_test.go`：身份键边界、分页稳定、重名列 ordinal 回归。
- 本包报告与证据位于 `reports/core/v31/C31-01/`。

## 兼容性与影响

- `core.CatalogReader`、`core.Paging`、`core.RelationInfo`、`core.ColumnInfo` 签名未变。
- 新增 `BrowseResult.Identities` 为可选 JSON 字段，旧消费端忽略即可。
- 目录页长超过 1000 现在夹紧；UI 应使用返回的生效 `Page.Limit/Offset`。
- 无权限对象从目录隐藏，`Total` 与可见项一致；这是有意的安全行为变化。
- 依赖、UI、共享窗口过程、全局状态未修改。

## Codex 接线建议

1. 对象树节点保存 `Identity.Key`，刷新/分页/换代时优先用键匹配，而不是仅用显示名。
2. 列节点使用 `Position` 作为稳定 ordinal；显示名允许重复。
3. 保留现有 Generation 取消与迟到载荷丢弃，不把旧页身份带入新代。
4. 合并后复跑 C3148 的 7 包测试与 vet，并保留 PG15/PG16 回环证据。

## 验收状态

- `status.ps1 -Package C31-01 -RequireCheckpoint`：50/50 PASS。
- 包末 `-RequireComplete` 在 end 标记建立后执行。
- 无越界文件；无双架构运行期冒烟声明，仅声明编译成功。
