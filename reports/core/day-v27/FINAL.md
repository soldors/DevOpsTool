# OpsTool day-v27 Core · FINAL

Status: PARTIAL
Evidence: LOCAL|checks/final-checkpoints.txt

## 总览

- 工作树：`D:/Codes/DevOpsTool/.cache/day-v27/core`
- 分支：`day-v27-core`
- 起点标签：`day-v27-core-follow-up-base`（`ae1d0a833cecfe528ebdfcabbc48110ee340326e`）
- 产品基线：`623cdc9`
- FINAL 验证基底：`87b6eb5539bfa98a029a1ac7e66bcb5c74f4243f`
- 结果：C1–C8、C10 为 PASS；C9 为 PARTIAL，原因是 PostgreSQL 适配器丢失 `timestamptz` 时区文本，属于 Codex 所有权。
- C1–C10 每项均有独立提交，逐项运行 `check-follow-up.ps1` 均返回 READY；没有推送、部署或跨线生产改动。

本 FINAL 为独立提交；其提交 SHA 以包含本文件的提交为准。完整起点、检查点及变更路径见 `checks/final-checkpoints.txt`。

## 逐项状态与检查点

| 项目 | 状态 | 独立检查点 | 实际交付 |
| --- | --- | --- | --- |
| C1 | PASS | `ea94741430e3e0b63d211e6186ae70002d88058a` | 缺列安全读取并视为 NULL，消除短行排序/筛选 panic；保留 Index、RowID 与快照不可变 |
| C2 | PASS | `7b4dbb35e165d3864c4d6ee83e46ced044145d8f` | CSV 提交补齐 Flush/Sync/Close/Rename，失败关闭后清理，取消保护原目标 |
| C3 | PASS | `c023d99e5d1428c2503e2b9b10231e5fd2ab182e` | Unicode dollar tag、标识符相邻 `$`、位置参数、E 字符串与嵌套注释边界 |
| C4 | PASS | `4aae3085343e8ca946283e0f11bdc23159be8601` | 可解析时间 Eq/Ne 按实际时刻比较；NULL 与非法文本既有语义保留 |
| C5 | PASS | `74d1f911950c8aac44eab0fd6e325b262d4634d1` | 取消、超时、Flush/Sync 后、提交中、Close 等待与立即重试阶段验收 |
| C6 | PASS | `e20564ef8df53fb6dd6f29eb613112598f230de8` | 混合数值比较去掉重复解析，保留精度与总序；分配下降 |
| C7 | PASS | `fabbc6fc8813b9fcafa7016842cb83eefbf67dcb` | 确定性语料、逐字节区间属性、300 个随机脚本与有界 fuzz |
| C8 | PASS | `bcffceb74e8002f97b0af3c1a3d2b7233823a770` | 独立 `encoding/csv` 读回、BOM/CRLF/行数/字节计数、空列与重复列 |
| C9 | PARTIAL | `95bcfab7dff4f7a2d5d9ec9dfcdb6cc358563a9f` | PG16 类型联验与真实失败证据；`timestamptz` 缺陷交 Codex |
| C10 | PASS | `87b6eb5539bfa98a029a1ac7e66bcb5c74f4243f` | 三包、全量、vet、双架构构建与 C5 压力；race 工具链缺项如实记录 |

每项的 Status、Evidence、命令、退出码、架构、环境及复跑步骤见对应 `C1/RESULT.md` 至 `C10/RESULT.md`。

## 生产修复位置与行为

仅修改任务允许的三个 Core 目录中的直接 Go 文件：

- `internal/core/result/view.go:199`：`cellAt` 对越界列返回 NULL 单元格。缺失列不等于显式空串；比较与筛选使用相同缺列语义，导出仍按既有空字段契约。
- `internal/core/export/export.go:66`：新增最小阶段注入点。`:234` 起按 Flush、context 检查、Sync、Close、context 检查、Rename 提交；失败路径先 Close 再 Remove。`:278` 将取消与截止映射为既有错误类别。
- `internal/core/sqltext/sqltext.go:109`：Unicode 标识符 rune 判定；`:262` 按前一个 rune 判断 E 字符串；`:297` 的 dollar tag 只接受合法标识符 tag，并拒绝标识符相邻 `$` 与 `$1$` 位置参数歧义。
- `internal/core/result/view.go:232`：时间 Eq/Ne 对双方可解析值比较实际时刻，范围操作继续使用时间总序。
- `internal/core/result/view.go:340`：`compareNumericTextTotal` 每侧只解析一次；可解析数值在前、非法文本按字节序，保持同值稳定排序。

新增测试均位于上述三个 Core 目录；C3/C9 live 测试使用隔离临时 PostgreSQL，不连接生产库。

## 关键原始证据

- 修复前失败与修复后通过：C1 `checks/c1-before-amd64.log` / `c1-after-amd64.log`；C2 `c2-before-amd64.log` / `c2-after-amd64.log`；C3 `c3-before-amd64.log` / `c3-after-amd64.log`；C4 `c4-before-amd64.log` / `c4-after-amd64.log`。
- 真实回环：C3 `checks/c3-loopback-summary.txt` 与 `c3-loopback-amd64.log.b64`；C9 `checks/c9-loopback-summary.txt`、`c9-loopback-amd64.log.b64`、`c9-loopback.csv.b64`。
- 性能前后：C6 `checks/c6-benchmark-before-amd64.log`、`c6-benchmark-after-amd64.log`、`c6-benchmark-after-386.log`。amd64 排序约 25.8–28.7 ms 降至 24.7–26.7 ms，分配由 105,035 降至 97,135 allocs/op。
- 模糊：C7 `checks/c7-fuzz-amd64.log`，PASS，121,704 次执行。
- CSV 字节：C8 `checks/c8-*.csv.b64` 保留独立读取器所校验的原始输出。
- 最终守门：C10 `checks/c10-package-amd64.log`、`c10-full-tests-amd64.log`、`c10-vet-amd64.log`、`c10-builds.log`、`c10-stress-cpu-matrix.log`、`c10-stress-386.log`。

PostgreSQL 子进程日志为 GBK/CRLF，使用 Base64 保存原始字节，避免 Git 文本归一化破坏证据。

## 最终验证命令与结果

环境：Windows x64，Go 1.26.1 windows/amd64，`CGO_ENABLED=0`；交叉目标 windows/386；无 gcc。

```text
go test ./internal/core/result ./internal/core/export ./internal/core/sqltext -count=1
# amd64 0；GOARCH=386 0
go test ./... -count=1
# amd64 0
go vet ./...
# 0
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o .cache/c10-build/opstool-amd64.exe ./cmd/opstool
# 0
GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -o .cache/c10-build/opstool-386.exe ./cmd/opstool
# 0
go test ./internal/core/export -run '^TestDay27C5' -count=100 -cpu=1,2,4
# amd64 0
GOMAXPROCS=1 go test ./internal/core/export -run '^TestDay27C5' -count=100
# amd64 0
GOARCH=386 go test ./internal/core/export -run '^TestDay27C5' -count=100 -cpu=1,2,4
# 386 0
```

构建产物只保存在本地 `.cache/c10-build/`，未作为提交内容。

### Race 环境缺项

```text
go test -race ./internal/core/result ./internal/core/export ./internal/core/sqltext -count=1
# 2: -race requires cgo
CGO_ENABLED=1 go test -race ./internal/core/result ./internal/core/export ./internal/core/sqltext -count=1
# 1: C compiler "gcc" not found
```

原始输出见 C10 `checks/c10-race-attempt.log` 与 `c10-race-cgo-attempt.log`。本轮不宣称 race detector 通过；需补齐 C 工具链后复跑。

## C9 · Codex 联调项

`internal/core/result/postgres_types_live_test.go:22` 的 `TestDay27C9PostgresTypesToViewCSV` 经正常 `postgresadapter.RunQuery` 复现：

```text
raw_precise=[2 0.10000000000000001 2023-12-31 23:30:00+00 ...]
snapshot_precise=[2 0.10000000000000001 2024-01-01 07:30:00 ...]
filtered=[]
csv=[header only]
```

同一时刻的三种偏移输入在数据库 UTC 中相同，但适配器 `cellFrom(time.Time, typeName)` 对 `timestamptz` 输出无偏移的本地时间文本，result 层因此偏移 8 小时。按 UTC 等值筛选应得到 `same,precise,base`，实际为空。

建议 Codex 在 `internal/adapters/postgres/adapter.go` 做最小修复（Core 未实施）：

```go
case time.Time:
    if typeName == "timestamptz" {
        return core.Cell{Value: value, Text: value.UTC().Format(time.RFC3339Nano)}
    }
    return core.Cell{Value: value, Text: value.Format("2006-01-02 15:04:05.999999999")}
```

复跑：

```text
OPSTOOL_PG_LIVE=1 OPSTOOL_C9_EVIDENCE_DIR=<repo>/reports/core/day-v27/C9/checks go test -tags live ./internal/core/result -run '^TestDay27C9' -count=1 -v
```

修复后应通过类型、NULL、精确数值、时间排序、同一时刻筛选及三行 CSV 原值断言；不得改变 `timestamp without time zone` 与 `date` 的既有格式。Core 未修改适配器、窗口、执行权限、审计或 SSH/SFTP。

## DevTools 采纳记录

对照 DevTools `8970b93a09a03c877a8a8fedff5a75b55bf39013`：

- `internal/exportio/exportio.go:45` `WriteAtomic`：采纳 Sync → Close → Rename 与失败 Close → Remove；`Sink.Write` 的写入前 context 检查原则与 OpsTool 阶段检查对齐。
- `internal/modules/sql_query/script_exec.go:230` `splitSQLStatementSpansDialect`：采纳扫描状态加原脚本字节区间；`byteOffsetOfRune`、`lineColumnAt` 的字节/rune 边界原则用于 C3/C7。
- `internal/ui/components/datagrid.go:1052` `Row.Cell`：采纳越界安全读取；`internal/ui/components/datagrid_filter.go:183` `VisibleDataIndices`：采纳只置换原始行下标的视图模型。
- 未复制或引入 DevTools 依赖，未改变 OpsTool 公共接口或安全行为。

## 复跑与交付边界

从上述工作树按各 RESULT 的命令执行。常规全量 `go test ./...` 不包含 live 标签；C9 live 在 Codex 修复前按预期退出 1，其余常规测试与构建退出 0。

代码、测试、报告与本地构建产物均留在工作树/缓存中；无远程推送或发布动作。
