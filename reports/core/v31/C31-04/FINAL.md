# C31-04 FINAL · CSV 原子提交、并发与磁盘故障

## 结论

- 轮次 C3251–C3300：50/50 已交付，49 PASS、0 PARTIAL、1 BLOCKED。
- 本包未修改生产代码；既有 CSV 编码、冻结请求、阶段提交、取消和 Windows 替换契约全部通过新增回归。
- BLOCKED 仅为 C3298 Race 检测器工具链缺项：Windows amd64 实跑在 `runtime/cgo` 因 gcc 不存在而构建失败，未进入测试用例。
- 已交付 Windows 覆盖矩阵、阶段闩锁、独立 CSV 回读、PG15.3/PG16.3 冻结导出链路和可复跑交接脚本。

## 实际变更与证据入口

- `internal/core/export/v31_export_test.go:16`：C3251–C3260 编码、BOM、CRLF、引用、换行、NULL/空值、投影和公式防护。
- `internal/core/export/v31_windows_test.go:23`：C3261–C3270 与本机 Windows 覆盖矩阵；`v31_windows_test.go:279` 增加 C3296 真实共享删除旧句柄对照。
- `internal/core/export/v31_stage_test.go:18`：C3271–C3280 首行前/写入中取消、Flush/Sync/Close 故障、超时、提交后取消、关停和重试。
- `internal/core/export/v31_concurrency_test.go:18`：C3281–C3285 不同目标、同目标交错、失败/取消隔离和同步异步归属。
- `internal/core/export/v31_capacity_test.go:23`：C3286–C3290 固定宽表、共享读取压力、CPU 1/2/4、按 ID 进度去重和关停回收。
- `internal/core/export/v31_capacity_windows_test.go:12`：压力读者显式使用 `FILE_SHARE_DELETE`；非 Windows 入口在 `v31_capacity_other_test.go:7`。
- `internal/core/export/v31_product_test.go:15`：C3294 Close 注入失败后立即重试，核对旧文件、精确字节和新 TransferID。
- `internal/adapters/postgres/v31_export_live_test.go:20`：C3291–C3293 的 PG15.3/PG16.3 10000 行宽表、RunID 冻结、改库后不重跑及投影筛选独立回读。
- `reports/core/v31/C31-04/checks/C3300-exception-matrix.md`：异常状态、CSV 字节预期、参考入口与复跑条件。
- `reports/core/v31/C31-04/checks/rerun-c31-04.sh`：从任意目录执行本包导出、result/postgres、真库、vet、双架构构建和 SHA256。

## CSV 与提交契约

- 成功文件为 UTF-8 BOM + CRLF；逗号、双引号、CR、LF 按 RFC 4180 编码，嵌入 LF 原样保留。
- NULL 与空字符串均输出空字段；公式触发字符加单引号，负号合法数值保持原文。
- `Order=nil` 表示全部快照行，显式空切片表示零数据行；`Columns=nil` 表示全部列，显式空切片输出零字段记录。
- 提交顺序保持写入 → Flush → 上下文检查 → Sync → Close → 上下文检查 → replacement。
- replacement 前的取消或失败保持旧目标并清理 `.part`；replacement 后的取消不回滚已提交文件。
- Windows replacement 使用删除访问和 `FILE_RENAME_REPLACE_IF_EXISTS | FILE_RENAME_POSIX_SEMANTICS`；特定不支持错误回退 `os.Rename`。

## 容量与真库结果

- C3286：固定 10000 行×20 列三次导出，中位耗时 31,856,200ns；3,610,074 字节；SHA256 `20150373b413d158741c56f152e908be8156c056bc60bb1c40dad1652430181f`。
- C3287：20 次替换、4 个共享删除读者完成 1825 次读取，只命中旧版或 20 个完整新版；最终为 v20，SHA256 `7344a65175a2bd00463b7635fcc1807ce79984b228cfc871637a42f0caac234f`。
- C3288：GOMAXPROCS 1/2/4 各 20 个任务，Flush/Sync/Close/Rename 均真实发生 20 次。
- C3289：5 个任务各 50 行，按 ID 收齐 250 个单调进度和 5 个终态，重复计数 0。
- C3291：PG15.3/PG16.3 各冻结 10000 行×4 列 RunID；CSV 均 252813 字节，SHA256 `40c82510dde157843a30b29bfc2014254e7b4ba9b87c772c7b9abdc8982ab880`。
- C3292：显示排序改变且真库源行更新后，旧冻结 Order 仍导出原始 1..10000；快照 RunID 与内容不变。
- C3293：筛选 `amount>=9998` 后投影 `label,id`；两版本独立 reader 均读回 `10000,9999,9998`，SHA256 `5bae319670cc09de178dfd3805eb54ab395127f91f21e84c144ab1962545c822`。
- C3294：首次 Close 注入失败保旧；重试文件精确等于 BOM + `value\r\nretry\r\n`，SHA256 `fe3b91bce9a3681ab384bdcc8190259f319028cc267669e062ee67e1066a5f67`。
- C3296：本机真实旧句柄共享删除时替换成功；旧句柄 SHA256 `a9e15aec...c6dd`，新路径 SHA256 `36c13ce1...c6e`，两者均完整。

## 验证

- `checks/C31-04-core-tests.jsonl`：Core 与 PostgreSQL 共 14 个包、600 个命名测试/子测试全部通过，0 fail、0 skip。
- `checks/C31-04-vet.txt`：`go vet` 无输出。
- `checks/C31-04-live-build.txt`：live 标签 result/postgres 测试以 `-count=1` 编译通过。
- `checks/C3297-sync-async.jsonl`：同步异步并发父用例和 5 个子用例均 PASS。
- `checks/C3300-rerun.txt`：交接脚本实跑退出 0；导出 48、result/postgres 144、真库 4 个命名用例全部 PASS。
- Windows amd64/386 全程序构建成功；生产代码未变，候选 SHA 与 C31-03 相同：
  - amd64：`edb6db5b50d042f1280409796158274b8440d41b9009b2dad923dcef0bfb2a70`
  - x86：`d28e07468326080cc614f17cb17646a3f665c82a1ff8104ee1a34564b1beaf7a`
- 候选留在 `D:/Codes/DevOpsTool/.cache/v31-core-build/C31-04/`；脚本实跑输出在其 `script-check/` 子目录。

## 支持边界与缺项

- C3295 是 100%/125% 应用调用参数的 `SIM_DPI` 契约核对，不是真实 DPI 切换、前台点击或窗口归属取证。
- 当前 Windows 覆盖来自本机 Windows 10.0.26300 amd64；未把它外推为独立 Win10、Win7 x64、RDP 或异实体显示器验证。
- C3298 已确认 `CGO_ENABLED=1` 仍因 PATH 无 gcc/clang 失败；普通并发测试不能替代 Race 检测器。复跑需受支持工具链提供 gcc，并执行 C3281–C3285；386 不作为 Race 支持架构。
- 未执行锁屏、真实 IME、Narrator、实体按键或桌面 UI 冒烟；本包无 UI 或共享窗口过程改动。

## DevTools 参考

- R01：`internal/modules/sql_query/schema_refresh.go` 的 `startNodeRefresh`/`resumeSchemaReexpand` 与 `schema_paging.go` 的 `trimSchemaPage`；参考局部刷新与分页边界。
- R03：`internal/ui/components/datagrid_filter.go` 的 `VisibleDataIndices` 与 `internal/exportio/exportio.go` 的 `WriteAtomic`；保持原快照、可见行和冻结导出顺序分离。
- R05：`internal/modules/sql_query/query_timeout.go` 的 `beginTabRun`/`releaseTimedOutRun`；保持 RunID/TransferID 归属，Core 不接管窗口过程。

## 交接

- Codex 可直接合并本包测试与报告；无生产 API、依赖、构建配置或共享线变更。
- C31-05 继续复用本包的取消、关停、事件归属和真库夹具，并在整线终验再次记录 Race 工具链缺项。
