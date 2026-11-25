# C31-05 FINAL · 只读任务生命周期与 Core 终验

## 结论

- 轮次 C3301–C3350：50/50 已交付，48 PASS、0 PARTIAL、2 BLOCKED。
- 本包生产代码 0 改动；新增 5 个测试文件，统一复验 PG15.3/PG16.3 权限、取消/超时、目标归属、结果/CSV、连接池恢复和关停。
- 全量 Core/PostgreSQL：14 个包、611 个命名测试/子测试通过，0 fail、0 skip；vet 无输出。
- 完整复跑脚本实际退出 0、耗时 90 秒；Windows amd64/386 构建成功，产物 SHA 与 C31-04 相同。
- BLOCKED 仅限 Race：amd64 链接工具链不完整；windows/386 本身不支持 Race。

## 实际变更与证据入口

- `internal/adapters/postgres/v31_permissions_live_test.go:19`：C3301–C3308、C3310 最小角色、写拒绝、只读事务、安全错误、重试、跨库目标和脱敏。
- `internal/adapters/postgres/v31_runtime_live_test.go:14`：C3311、C3312、C3317、C3318 服务端取消信号、超时重试、PID 复用和后端终止恢复。
- `internal/adapters/postgres/v31_e2e_live_test.go:20`：C3321–C3325、C3327 合成资产冻结、双版本数值/时间、原序/筛选 CSV、截断 Outcome 和双环境隔离。
- `internal/core/exec/v31_lifecycle_test.go:13`：C3313–C3316、C3319、C3320 写拒绝/取消竞态、重复 Start、Close 等待、迟到终态、会话归属和重复取消。
- `internal/core/export/v31_endtoend_test.go:19`：C3326、C3329、C3330 会话退出、查询/导出混合取消和四阶段失败恢复。
- `reports/core/v31/C31-05/checks/rerun-c31-05.sh`：定向、全量、live、vet、双架构构建、SHA 和 Race 探针的一键复跑。

## 只读与生命周期结果

- PG15.3/PG16.3 最小角色 SELECT 均返回；写入均返回 SQLSTATE 42501、适配器 `ErrPermission`，插入行数 0。
- 只读事务 `current_setting('transaction_read_only')` 两版本均为 `on`；无权限隐藏表查询返回安全 Permission 摘要且不含合成密码。
- 正常查询 42、缺表错误 Internal、立即重试 43；两版本 RunID 均更新。
- 慢查询取消在 `pg_stat_activity` 见 `wait_event=Timeout`，取消后后端退出；本机约 21–22ms。
- 150ms 查询超时分类 Timeout、释放运行槽，立即重试 SELECT 44 成功。
- 池释放后重新取得同一 PID；终止旧后端后第 2 次尝试取得新 PID，查询成功且无连接泄漏。
- 写拒绝与取消竞态终态为 canceled，保留驱动 `cause_kind=permission`；未擅改既有原因保留语义。
- 重复 Start 返回 ErrState；忽略取消 180ms 的 runner 使 Close 实际等待 180ms；旧终态晚到不扰动新任务。
- 同库不同 SessionID/Generation 的事件各自归属；重复取消 20 次只产生 1 个终态。

## 同数据与文件结果

- 固定三行大整数、28 位小数、UTC 时间、NULL 样本在 PG15/PG16 逐字段一致，摘要 `bab15cf7...4b3`。
- 10000 行原序 CSV 两版本 SHA 均为 `40c82510...ab880`；3 行筛选 CSV 均为 `6ca935b9...7fb9`。
- 10001 行源截断为 10000：Notice 含上限，Outcome.RowsWritten=10000，CSV 10001 条记录、58901 字节。
- 两个临时环境并发导出的 marker/库名正确，SHA 分别为 `70a314d5...33e0` 与 `0c09da16...5e60`，无串输出。
- 会话退出取消导出保持旧目标；查询 RunID 与导出 TransferID 前缀不同、事件归属独立。
- Flush/Sync/Close/Replace 注入失败均保持旧文件；重试约 3–4ms 成功，阶段 trace 与摘要已记录。

## 压力、工具链与构建

- C3331：GOMAXPROCS=1 连续 3 轮，33 个命名 run/pass，0 fail/skip。
- C3332：GOMAXPROCS 1/2/4 矩阵共 33 个命名 run/pass，收敛断言全过。
- C3336：512 行同数据 amd64/386 顺序 SHA `c42a43d6...b0b446`、CSV SHA `3e0b9a1e...4fd42` 完全一致。
- C3343：全量 14 包、611 个命名 run/pass；vet 0 字节。
- C3349：42 行复跑脚本实跑 90 秒；定向 11、全量 611、live 22 个命名用例全通过。
- amd64 SHA256：`edb6db5b50d042f1280409796158274b8440d41b9009b2dad923dcef0bfb2a70`。
- x86 SHA256：`d28e07468326080cc614f17cb17646a3f665c82a1ff8104ee1a34564b1beaf7a`。
- 候选留在 `D:/Codes/DevOpsTool/.cache/v31-core-build/C31-05/script-check/`；生产代码未变，因此与 C31-02 起产物一致。

## Race 与其他支持边界

- C3333：默认 gcc 不存在；改用已安装的 `zig cc` 后，Race 链接缺 `WaitOnAddress`、`WakeByAddressSingle`、`WakeByAddressAll`，未进入测试。
- C3334：`GOARCH=386` 明确返回 `-race is not supported on windows/386`。
- 普通并发、单核多轮和 CPU 矩阵不能替代 Race 检测器；两项保持 BLOCKED。
- 当前主机 Windows 10.0.26300 amd64；无 Win7 SP1 x86 目标机，C3337 仅核对构建入口与说明。
- 未执行 RDP、锁屏、真实 IME、Narrator、实体按键或独立 Win10/Win11；本包无 UI 改动。
- 100%/125% 参数契约模拟已在 C31-04 记录，不作为真实 DPI 取证。

## 跨线与 DevTools 参考

- `internal/core/audit/query.go:140` 的 `sqlPreview` 参数未写入 `Record.SQLPreview`；最小复现和建议 diff 见 `checks/C3309-audit-handoff.md`。审计属 GLM 线，Core 未修改。
- R01：`internal/modules/sql_query/schema_refresh.go` 的 `startNodeRefresh`/`resumeSchemaReexpand` 与 `schema_paging.go` 的 `trimSchemaPage`；参考局部刷新与分页边界。
- R03：`internal/ui/components/datagrid_filter.go` 的 `VisibleDataIndices` 与 `internal/exportio/exportio.go` 的 `WriteAtomic`；保持原快照、可见行和冻结顺序分离。
- R05：`internal/modules/sql_query/query_timeout.go` 的 `beginTabRun`/`releaseTimedOutRun`；保持任务归属和迟到终态边界。

## 交接

- Codex 可直接合并本包 5 个测试文件、报告与复跑脚本；无生产 API、依赖、构建配置或共享窗口改动。
- 在完整 Race 工具链上补 C3333；386 保持不支持记录。
- 整线汇总、五包标签、最终产物 SHA 和支持边界见 `reports/core/v31/FINAL.md`。
