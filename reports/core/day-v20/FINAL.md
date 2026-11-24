# day-v20 Core Agent 交付汇总

Status: PASS
Evidence: BUILD|checks/final-three-packages-amd64.log
Evidence: BUILD|checks/final-three-packages-386.log
Evidence: INJECT|checks/final-go-test-amd64.log
Evidence: BUILD|checks/final-go-test-amd64-rerun.log
Evidence: BUILD|checks/final-go-test-386.log
Evidence: INJECT|checks/final-ui-failure-recheck-amd64.log
Evidence: BUILD|checks/final-go-vet-amd64.log
Evidence: BUILD|checks/final-go-vet-386.log
Evidence: LOCAL|checks/final-env-amd64.txt
Evidence: LOCAL|checks/final-env-386.txt

## 范围与环境

- 工作树：`D:\Codes\DevOpsTool\.cache\day-v20\core`。
- 分支：`day-v20-core`；起点标签：`day-v20-core-follow-up-base`。
- 本线最终代码 HEAD（FINAL 提交前）：`d2ddeb6a50e30682f56b2735c51d13e631d9e0c0`。
- 已核对 `git diff --name-only day-v20-core-follow-up-base..HEAD`：生产改动仅 `internal/core/result`、`internal/core/export`、`internal/core/sqltext` 的直属 Go 文件，其余为本线报告与证据。
- 环境：Windows、Go 1.26.1；分别实跑 `windows/amd64` 与 `windows/386`，两者 `CGO_ENABLED=0`。
- 代码、报告和证据均保留本地，未推送。

## 任务台账

| ID | Status | RESULT 检查点 | 交付与结论 |
| --- | --- | --- | --- |
| C1 | PASS | `2ad673072ab23adcb4ba9295b3d02e3637fffed8` | 精确数值排序/筛选，证明 `2^53+1` 与高精度小数不再被判相等。 |
| C2 | PASS | `66f80c159e9e306016685d7e7354f05114a4c829` | 修复分页 `offset+limit` 溢出，核实筛选/分页的 RowID 与原始 Index。 |
| C3 | PASS | `9c70b4bd3269e989b48bbe6e8453712012c23248` | SQL 选区端点对齐 UTF-8 rune 边界，保留光标与反向选区语义。 |
| C4 | PASS | `251e111893502736b26e1583558628769252940f` | 异步导出启动时冻结 Order/Columns，保留 nil 与显式空切片区别。 |
| C5 | PASS | `5b1f198ef4946af255dd5181200ee03bdd9f1631` | 验证取消、超时、提交临界点、重命名失败、重试和 Windows 覆盖；未发现产品缺陷。 |
| C6 | PASS | `7e6808958a729ed7df0da5f8b71bbab352688ba0` | 固定万行宽表基准，精确比较从约 273.9 万 allocs/op 降至 98 allocs/op。 |
| C7 | PASS | `da8fd5d26fb6cd61b9a28828ef21b81e51f7624c` | PostgreSQL 16 回环核实 int8/numeric 类型、原值文本、sort/filter 与真实 CSV；复跑两个指定既有测试。 |
| C8 | PASS | `2f12e9bd29e0c4803729aa15251e7949a6da4a03` | 修复混合有限/非法数值排序环；复审后进一步拒绝多小数点/非十进制旁路，并用 big.Int 处理超长指数。 |
| C9 | PASS | `d2ddeb6a50e30682f56b2735c51d13e631d9e0c0` | 同目标提交、取消隔离、Close 与 Start 竞争验收；复审后以进度 gate 消除单核时序抖动。 |
| C10 | PASS | `6cdfa736ca6e39056ff495a569cd9cfcdc8589e4` | 独立 CSV 读回；修复超范围负科学计数法被误加公式前缀。 |

每项详细命令、修复前/后证据和联调项见对应 `reports/core/day-v20/<ID>/RESULT.md`。C1–C10 均通过 `check-follow-up.ps1 -Agent Core -Task <ID>`，返回 READY 与对应检查点。

## 最终守门

| 命令 | amd64 | 386 |
| --- | --- | --- |
| `go test ./internal/core/result ./internal/core/export ./internal/core/sqltext -count=1 -v` | 0 | 0 |
| `go test ./... -count=1` | 首跑 1；复跑 0 | 0 |
| `go vet ./...` | 0 | 0 |

三包定向日志确认 `result`、`export`、`sqltext` 全部通过。两种架构的 vet 均无输出且退出码为 0。

### amd64 首跑 UI 波动

首次全量测试退出 1：`cmd/opstool` 的 `TestFollowupAuditCompactKeyboardOpenAndClose` 在 `mockService.Submit` 中 nil 解引用，栈顶涉及 `service_windows.go:115`、`ops_windows.go:131`、`interaction_windows.go:209`。原始失败日志为 `checks/final-go-test-amd64.log`。

随后单独复跑该测试通过（0），再次全量 `go test ./...` 也通过（0）。本线未修改 `cmd/opstool`，因此不将该窗口问题纳入 Core 修复；它仍作为顺序依赖/不稳定迹象交 Codex 复查，不隐去首跑失败。

## 性能复核

C8 复审修复后重新执行 C6 基准：amd64 精确路径 33.6–37.6 ms/op、约 85.4 KB/op、98 allocs/op；float64 基线 68.2–71.5 ms/op、约 85.4 KB/op、98 allocs/op。常规有限值仍为无分配 int64 快速路径，只有超长指数使用 big.Int。

## DevTools 实际参考

参考提交：`8970b93a09a03c877a8a8fedff5a75b55bf39013`。

- `internal/exportio/exportio.go`：`WriteAtomic`、`Sink.Write`、`probeTarget`，用于核对原子提交、取消清理与目标探测。
- `internal/modules/sql_query/script_exec.go`：`executionSQLScript`、`byteOffsetOfRune`、`lineColumnAt`、`splitSQLStatementSpansDialect`，用于核对 UTF-8 偏移与 SQL 选区语义。
- `internal/ui/components/datagrid_filter.go`：`VisibleDataIndices` 及其副本、nil/empty、行身份测试，用于核对视图行索引与 CSV 投影。

参考实现仅用于对照；最终行为以 OpsTool 当前公共接口、快照契约和安全边界为准，未引入 DevTools 依赖。

## 独立复审闭环

首轮复审发现并已修复：

- C8 多小数点/非十进制旁路与超长指数溢出仍可形成排序环；旧实现失败证据和修复后 amd64/386 属性测试均保存在 C8 报告中。
- C9 三个测试在大快照完成前未真正取消/Close；已改为进度回调 gate，单核 1000 次、CPU 1/2/4 各 100 次、386 100 次全部通过。

复审者随后复核三项均为 RESOLVED，C8/C9 机检再次 READY。复审还指出一个既有时间列比较器问题，见下方 Codex 清单；本线未扩大到 C8 数值任务之外修改时间语义。

## 环境缺口与未覆盖项

- C9 race detector 未运行：默认 cgo 关闭；`CGO_ENABLED=1` 后本机无 `gcc`。已用单核 1000 次、CPU 1/2/4 各 100 次及 386 100 次可控时序压力测试替代，不声称 race detector 通过。
- C7 真库测试需显式设置 `OPSTOOL_PG_LIVE=1`；本次已实际运行 PostgreSQL 16 回环并通过。PostgreSQL 子进程日志为 GBK/CRLF，已保存 Base64 原始字节。
- C5 未做断电持久性实验。DevTools `WriteAtomic` 有显式 `temp.Sync()`，OpsTool 当前无该调用；没有无证据改动产品源码。
- CSV 既有表达中 NULL 与空串不可区分；本次只核实并记录，不静默改变格式。

## Codex 联调清单

1. 将 DeepSeek D9 的旧错误预期 `TestD20SharedCompareBigIntPrecisionRepro` 改为正确精度预期，并联调 UI 网格筛选/排序。
2. 复查 amd64 首跑 `TestFollowupAuditCompactKeyboardOpenAndClose` 的 nil 崩溃；孤立复跑与全量复跑均通过。
3. C7 未改 PostgreSQL 适配器；真库测试默认跳过，联调时按 C7 RESULT 的环境变量补测。
4. C9 同目标语义为最后一次成功提交获胜；UI 应按 TransferID 更新各自终态，不应假设先发起任务最终获胜。
5. 如需 race detector、断电持久性或 NULL 可区分 CSV，应分别补工具链/产品契约后再实施。
6. 既有时间列比较器仍有混合可解析/不可解析文本的排序环：`2024-01-01T00:30:00+01:00 < 2024-01-01T00:00:00Z < 2024-01-01T00:15:00Z-invalid < 第一个值`。这不属于 C8 数值任务，本线未改；建议按“可解析时间分类 + 不可解析文本”另开修复与回归。
