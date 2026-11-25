# C3300 · CSV 异常状态、字节预期与复跑交接

## 异常状态矩阵

| 场景 | 精确用例 | 终态 / 错误种类 | 旧目标 | 临时文件 | 事件归属 |
| --- | --- | --- | --- | --- | --- |
| 首行前取消 | `TestV31C31Stages/C3271` | `canceled` / `ErrCanceled` | 保持旧字节 | 0 | 每任务一个终态 |
| 写入中取消 | `TestV31C31Stages/C3272` | `canceled` / `ErrCanceled` | 保持旧字节 | 0 | 每任务一个终态 |
| Flush 失败 | `TestV31C31Stages/C3273` | `failed` / `ErrStorage` | 保持旧字节 | 0 | 阶段为 flush,close |
| Sync 失败 | `TestV31C31Stages/C3274` | `failed` / `ErrStorage` | 保持旧字节 | 0 | 阶段为 flush,sync,close |
| Close 失败 | `TestV31C31Stages/C3275` | `failed` / `ErrStorage` | 保持旧字节 | 0 | 立即重试成功 |
| 提交前超时 | `TestV31C31Stages/C3276` | `failed` / `ErrTimeout` | 保持旧字节 | 0 | 不发布 succeeded |
| 提交后取消 | `TestV31C31Stages/C3277` | `succeeded` / 无错误 | 保留新提交 | 0 | 不回滚已提交文件 |
| 写入中关停 | `TestV31C31Stages/C3278` | `canceled` / `ErrCanceled` | 保持旧字节 | 0 | Close 等待任务回收 |
| 同目标立即重试 | `TestV31C31Stages/C3279` | 重试 `succeeded` | 新完整版本 | 0 | 新 TransferID |
| 非法行索引 | `TestC4InvalidIndicesKeepTargetAndCleanTemp` | `failed` / `ErrInvalid` | 不创建目标 | 0 | 同步返回分类错误 |
| Windows 独占旧文件 | `TestV31C31WindowsFS/C3264` | `failed` / `ErrStorage` | 保持旧字节 | 0 | 替换失败不误报成功 |
| 替换失败 | `TestV31C31Concurrency/C3283` | `failed` / `ErrStorage` | 保持旧字节 | 0 | 不影响另一成功任务 |
| 同目标交错提交 | `TestV31C31Concurrency/C3282` | 两个 `succeeded` | 仅完整 a 或完整 b | 0 | ID 与 Path 不混用 |
| 共享删除旧句柄 | `TestV31C31WindowsFS/C3296` | `succeeded` | 新路径为新字节 | 0 | 旧句柄仍读旧完整版本 |

## CSV 字节预期

- 所有成功文件以 UTF-8 BOM `EF BB BF` 开始，记录分隔符为 CRLF。
- 单列 `value`、单行 `retry`、含表头的精确字节为 `EF BB BF 76 61 6C 75 65 0D 0A 72 65 74 72 79 0D 0A`，SHA256 `fe3b91bce9a3681ab384bdcc8190259f319028cc267669e062ee67e1066a5f67`。
- 逗号、双引号、CR、LF 按 RFC 4180 加倍引号并整体括起；嵌入 LF 保留，不统一改写成 CRLF。
- NULL 与空字符串均输出空字段；文字 `NULL` 保持 `NULL`。
- `=`, `+`, `@` 及前置空白后的同字符加单引号防护；负号合法数值保持原文。
- `Order=nil` 表示快照全部行，显式空切片表示零数据行；`Columns=nil` 表示全部列，显式空切片输出零字段记录。
- 独立读取使用标准 CSV reader；BOM 先剥离，嵌入 CRLF 的规范化差异另用原始字节断言核对。

## 复跑脚本与证据

- `checks/rerun-c31-04.sh` 从任意目录运行，默认把日志和候选写到 `checks/rerun/`，也可传入独立输出目录。
- 脚本依次执行本包导出定向套件、result/postgres 回归、PG15/PG16 真库链路、vet、Windows amd64/386 构建与 SHA256。
- 脚本检测到 gcc 时才执行 Race；当前机器没有 gcc/clang，因此 Race 保持 BLOCKED，不把构建失败当成测试通过。
- 当前 Race 缺项的复跑条件：在受支持工具链上提供 gcc，设置 `CGO_ENABLED=1`，运行 `TestV31C31Concurrency` 的 C3281–C3285；386 不作为 Race 支持架构。
- `C3298-race.jsonl` 记录实际失败位于 `runtime/cgo`：`C compiler "gcc" not found`，尚未进入任何测试用例。
- 普通并发与阶段语义已由 `C3297-sync-async.jsonl` 和 `C3286-C3290.jsonl` 在 `CGO_ENABLED=0` 下验证，但不能替代 Race 检测器证据。

## 参考入口

- R01：`internal/modules/sql_query/schema_refresh.go` 的 `startNodeRefresh`/`resumeSchemaReexpand` 与 `schema_paging.go` 的 `trimSchemaPage`；仅参考局部刷新和分页边界。
- R03：`internal/ui/components/datagrid_filter.go` 的 `VisibleDataIndices` 与 `internal/exportio/exportio.go` 的 `WriteAtomic`；保持原快照、可见行和冻结导出顺序分离。
- R05：`internal/modules/sql_query/query_timeout.go` 的 `beginTabRun`/`releaseTimedOutRun`；保持 RunID/TransferID 归属，Core 不接管窗口过程。
