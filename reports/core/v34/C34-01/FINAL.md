# C34-01 FINAL · PostgreSQL 列目录与只读预览契约

轮次：C3601–C3650。状态：50/50 PASS，无 BLOCKED。代码、证据与报告均留在本地 `v34-core`，未推送、合并或分发。

## 交付

- 新增显式 `browse.ObjectRef` 与 `ColumnDetail`：资产、驱动、数据库、schema、关系、对象类型、列序号、可空、原始/显示/基类型、OID、modifier、类型类别、默认表达式、注释与生成列标记。定义：`internal/core/browse/object.go:21`、`internal/core/browse/object.go:53`。
- 新增 `browse.Service.StartColumns`：沿用 BrowseID/SessionID/Generation 与 loading→ready/failed/canceled；所有事件回显同一对象引用，旧代/同层旧请求不发布列结果。入口：`internal/core/browse/browse.go:180`。
- 新增 PostgreSQL `ColumnsForRef`：参数化对象名，按列级 SELECT 权限过滤，支持表、视图、物化视图、外部表、分区表；不存在、类型变化、无权限分别分类。实现：`internal/adapters/postgres/column_catalog.go:29`。
- 新增纯文本 `BuildPreview`：只生成带引号的 `SELECT ... FROM ... LIMIT ...`，nil 列集合为全部、显式空集合拒绝，固定上限 10,000，不执行 SQL。实现：`internal/adapters/postgres/preview.go:21`。
- 预览消费仍走现有 `exec.Service.Start/Run`，真实 RunID、冻结目标、只读权限与快照由执行服务产生。执行入口：`internal/core/exec/service.go:82`、`internal/core/exec/lifecycle.go:24`。
- 三份优先消费说明已发布：`reports/core/v34/C34-01-CONSUMER.md`、`C34-02-CONSUMER.md`、`C34-03-CONSUMER.md`；可复跑样本见 `reports/core/v34/C34-01/HANDOFF.md`。

## 实际修复与证据

- C3616–C3620：测试侧 typed-nil `*core.Error` 写入 `error` 接口造成假失败；修前/修后 JSONL 均保留，双版本标识符实际执行通过。
- C3636–C3640：修正测试夹具的返回值与域限定名；C3640 发现适配器统计 `total` 后未回填 `Page.Total`，已在 `internal/adapters/postgres/column_catalog.go:105` 修复。300 列在 PG15/PG16 的总数、顺序、稳定键和尾页均通过。
- C3626–C3630：旧对象 42P01 映射 `not-found`，旧列 42703 映射 `invalid`；权限撤销、空结果与 RunID 归属通过。
- C3641–C3645：失败/取消/12 路交错/十次冷重开后 OpsTool 连接计数归零；恶意对象名参数化，错误摘要不披露合成口令。

## 验证范围

- 十组五轮证据均由非缓存 `go test -json -count=1` 产生，台账逐行引用同一组固定 SHA；50 行台账通过检查点。
- 授权回环：PG15.3（server_version_num 150003）与 PG16.3（160003），临时数据目录、合成角色、`127.0.0.1`。覆盖目录元数据、对象类型、标识符执行、预览消费、字段边界、资源与交接。
- C34-01 包回归：`checks/C3650-package-regression.jsonl`，64 个命名 pass、0 fail；`checks/C3650-vet.log` 为空，vet 通过。
- 未构建候选；UI 消费方为 DeepSeek/Codex，共享入口、全局状态、依赖与分发不在本线范围。

## 采用参考

- DevTools R01 `internal/modules/sql_query/schema_refresh.go:210` `startNodeRefresh`：局部刷新与全树刷新分离；本包用显式对象引用和代数取消落实同层刷新。
- 现有项目 `internal/core/browse/browse.go`、`internal/adapters/postgres/catalog.go`：保留原目录入口与分页/列级 SELECT 语义，仅新增 v34 详情与预览契约。

## 未验项与下一步

- SQL UI 实际控件消费、Codex 共享接线、合并回归与用户分发待对应责任方执行。
- 本包无前台目标机要求；未声称 UI 或分发验收。
- C34-02 起接执行诊断与显式重试，消费口径见 `reports/core/v34/C34-02-CONSUMER.md`。
