# OpsTool v31 Core 整线 FINAL

## 总结

- 五包 250 轮全部交付：247 PASS、0 PARTIAL、3 BLOCKED。
- 工作树：`D:/Codes/DevOpsTool/.cache/long-run-v31/core`；分支：`v31-core`。
- 派发基线：`v31-baseline = 5e55a30b5ce668dd4b6d45ec660fbbe94e134068`；产品基线：`bf5bc4961321e0f62b6f4bdccc79f4013960603c`。
- 代码、证据和标签均留本地；未推送、合并、部署或修改其他线路代码。

## 五包结果

| 包 | 轮次 | 结果 | 结束提交 |
| --- | --- | --- | --- |
| C31-01 PostgreSQL 目录、连接与分页 | C3101–C3150 | 50 PASS | `f986f2f36d9e09250c6d623fbb8acdfdb329b2a3` |
| C31-02 SQL 分词、选区与方言 | C3151–C3200 | 50 PASS | `78a397aaddd8a3ccbb8425d9b63102ff2b019900` |
| C31-03 结果比较、视图与宽表性能 | C3201–C3250 | 50 PASS | `661f77e1df5320d89be7149e174070086659ce11` |
| C31-04 CSV 原子提交、并发与磁盘故障 | C3251–C3300 | 49 PASS、1 BLOCKED | `059155759b1bc1d7c9a2b1bb4f2dd29dad62b89f` |
| C31-05 只读任务生命周期与 Core 终验 | C3301–C3350 | 48 PASS、2 BLOCKED | 见 `v31-C31-05-end` |

- 后一包 start 均等于前一包 end；连续性证据见 `C31-05/checks/C3348-tag-continuity.txt`。
- BLOCKED：C3298 与 C3333 为同一 amd64 Race 链接工具链缺项；C3334 为 windows/386 不支持 Race。

## 生产代码变更

- `internal/adapters/postgres/catalog.go`：目录分页归一、权限过滤和有效 Limit/Offset 回填（C31-01）。
- `internal/core/browse/browse.go`：稳定 `ObjectIdentity` 和长度前缀键（C31-01）。
- `internal/core/sqltext/sqltext.go`：新增词法 `Diagnostic`/`Diagnose`，既有 SplitAll/Locate 行为保持（C31-02）。
- C31-03、C31-04、C31-05 生产代码 0 改动，只新增测试、证据和报告。
- 未修改公共契约、UI、依赖、构建配置、审计或共享窗口过程。

## 当前源码终验

- `C31-05/checks/C3343-core-tests.jsonl`：`CGO_ENABLED=0` 全量 Core/PostgreSQL 共 14 个包、611 个命名测试/子测试 run/pass，0 fail、0 skip。
- `C31-05/checks/C3343-vet.txt`：总 vet 无输出。
- `C31-05/checks/C3335-live.jsonl`：live 标签三组真库测试 22 个命名用例全部命中并通过。
- `C31-05/checks/C3349-rerun-index.txt`：42 行复跑脚本实际退出 0、耗时 90 秒；定向 11、全量 611、live 22 个命名用例通过。
- 前序包关键回归：C31-01 7 包/253 命名用例；C31-02 sqltext 83；C31-03 14 包/547；C31-04 14 包/600。当前 611 为最终源码全量结果。

## 双架构产物

- Windows amd64：`edb6db5b50d042f1280409796158274b8440d41b9009b2dad923dcef0bfb2a70`。
- Windows x86：`d28e07468326080cc614f17cb17646a3f665c82a1ff8104ee1a34564b1beaf7a`。
- 两者在 C31-02 起生产源码未再变化，C31-03/C31-04/C31-05 复跑 SHA 一致。
- 最终候选保存在 `D:/Codes/DevOpsTool/.cache/v31-core-build/C31-05/script-check/`，未进入 Git 工作树。
- C3243/C3336：512 行同数据 amd64/386 顺序摘要 `c42a43d6...b0b446`、CSV 摘要 `3e0b9a1e...4fd42` 一致。

## 实机与真库证据

- 当前主机：Windows 10.0.26300 amd64；PostgreSQL 15.3（150003）与 16.3（160003）使用临时集群、回环端口和合成数据。
- 目录取消/重试、稳定对象身份、UTF-8 选区、实际 PG 方言、精确数值/时间排序、CSV 原子提交、Windows 共享替换、阶段故障、服务端取消、超时重试、池 PID 复用/后端终止恢复均有真机或真库证据。
- C3296：真实共享删除旧句柄替换后，旧句柄与新路径各自完整。
- C3311：慢查询取消见服务端 `wait_event=Timeout`，取消后后端退出；本机约 21–22ms。
- C3321–C3327：双版本同数据结果、10000 行 CSV、10001 行截断和双临时环境隔离一致。
- 未把当前主机外推为独立 Win10/Win11、Win7 x64、RDP、锁屏、真实 IME、Narrator 或实体按键环境。

## Race 与 Win7 缺项

- amd64 Race：gcc 不存在；使用已安装 Zig 后链接缺 `WaitOnAddress`、`WakeByAddressSingle`、`WakeByAddressAll`，未进入测试。复跑需完整 MinGW/Windows SDK 链接工具链。
- windows/386 Race：明确不支持，已记录实际编译输出。
- 普通并发、单核多轮和 CPU 矩阵不能替代 Race 检测器。
- 当前无 Win7 SP1 x86 目标机；仅核对 `scripts/build.ps1 -Win7 -GoExe` 与 README 的 SP1/KB2533623 说明。用户已有首轮 Win7 SP1 x86 通过记录按原范围引用，不作为当前候选新实测。

## DevTools 参考

- R01：`internal/modules/sql_query/schema_refresh.go` 的 `startNodeRefresh`/`resumeSchemaReexpand` 与 `schema_paging.go` 的 `trimSchemaPage`。
- R03：`internal/ui/components/datagrid_filter.go` 的 `VisibleDataIndices` 与 `internal/exportio/exportio.go` 的 `WriteAtomic`。
- R05：`internal/modules/sql_query/query_timeout.go` 的 `beginTabRun`/`releaseTimedOutRun`。
- 仅借鉴身份、刷新、冻结顺序和任务归属边界；未复制 UI 或修改公共窗口过程。

## 交接

- Codex 可直接审核本线提交；共享接线、合并和回归由 Codex 统一处理，分发由用户执行。
- 跨线最小复现：`internal/core/audit/query.go:140` 的 `sqlPreview` 未写入 `Record.SQLPreview`，建议与影响面见 `C31-05/checks/C3309-audit-handoff.md`；Core 未修改 GLM 所有权文件。
- 复跑入口：`C31-04/checks/rerun-c31-04.sh`、`C31-05/checks/rerun-c31-05.sh`。
- 最终收件命令：`status.ps1 -Agent Core -RequireComplete`；允许 `READY_WITH_GAPS`，但不得把 BLOCKED 改写为 PASS。
