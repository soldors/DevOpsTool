# C34-01 INTEGRATION · Core 与 SQL UI 接线

## Core 已提供

| 消费方 | 入口 | 输入 | 输出/边界 |
| --- | --- | --- | --- |
| 对象详情 | `browse.Service.StartColumns`（`internal/core/browse/browse.go:180`） | 冻结 `Target`、`SessionID`、`Generation`、`ObjectRef`、`Paging` | `BrowseID`；事件 `Payload=*ColumnPage`，失败/取消仍带原 `object` |
| 列详情适配 | `postgres.Adapter.ColumnsForRef`（`internal/adapters/postgres/column_catalog.go:29`） | 显式对象引用、列级权限、分页 | `ColumnDetail`；原始/显示类型与生成列不丢失 |
| 预览文本 | `postgres.BuildPreview`（`internal/adapters/postgres/preview.go:21`） | 完整可见列页、可选列名、limit | `Preview.SQL`；不连接数据库、不执行 |
| 明确执行 | 现有 `exec.Service.Start/Run`（`internal/core/exec/service.go:82`、`internal/core/exec/lifecycle.go:24`） | 用户把预览 SQL 放入 `exec.Request.SQL` | 原 RunID、冻结 Target、只读 Permission、ResultSnapshot |

## SQL UI 接线顺序

1. 从目录选择结果构造 `ObjectRef`，不要用显示名或拼接字符串充当身份。
2. 订阅 `EventBrowse`，按 `ID + SessionID + Generation` 归属；旧代直接丢弃。
3. ready 时展示 `ColumnPage.Columns`；failed/canceled 展示 `Err.Kind/Message` 与原 `object`，不保留旧列。
4. 全列或明确列集合生成预览；展示、复制、插入均不触发执行。
5. 用户明确执行后新建 `exec.Request`，由执行服务生成新 RunID；不得伪造或复用预览任务 ID。
6. 对象刷新、切库、切 schema、切连接都必须换新引用；同名对象不合并。

## 兼容与所有权

- 保留现有 `core.ColumnInfo`、`CatalogReader`、`BrowseRequest/BrowseResult` 与原 `Columns` 入口；没有修改共享 `internal/core/contracts.go`、`model.go`、`events.go`、`states.go`。
- 新契约位于 Core 自有 `internal/core/browse` 与 `internal/adapters/postgres`；未新增依赖，未修改全局状态或公共窗口过程。
- 旧消费者可继续使用原目录入口；新消费者使用 `StartColumns/ColumnsForRef/BuildPreview`。
- PostgreSQL 错误分类在 `internal/adapters/postgres/errors.go` 增加 42P01/42703；旧错误枚举不改名。

## 联审检查点

- 字段与 JSON 样本：`reports/core/v34/C34-01/HANDOFF.md`、`checks/C3646-C3650-consumer-handoff.jsonl`。
- 双版本原始结果：`checks/C3606-C3610-column-metadata.jsonl`、`checks/C3616-C3620-identifiers.jsonl`、`checks/C3646-C3650-consumer-handoff.jsonl`。
- 执行归属：`checks/C3626-C3630-preview-consumption.jsonl`。
- 资源与脱敏：`checks/C3641-C3645-resources-security.jsonl`。
- 待 Codex：共享入口接线、跨线回归、合并与候选构建；待 DeepSeek：SQL UI 消费与前台验收。
