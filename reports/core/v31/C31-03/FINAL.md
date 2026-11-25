# C31-03 FINAL · 结果比较、视图与宽表性能

## 结论

- 轮次 C3201–C3250，50/50 PASS，0 PARTIAL，0 BLOCKED。
- 本包只新增测试与证据，未修改 `internal/core/result/view.go` 或其他生产代码；既有精确比较、稳定视图和行身份契约全部通过复验。
- 交付固定 10000×12 宽表基线、PG15.3/PG16.3 真库排序/筛选/CSV 联验、amd64/386 同摘要对照、无 GDI 消费端契约和 UI 输入类型交接。

## 实际变更与证据入口

- `internal/core/result/v31_result_test.go:17`：C3201–C3230 精确数值、时间、Unicode、多谓词、稳定排序、短行、重复列、分页和冻结导出。
- `internal/core/result/v31_performance_test.go:26`：C3231–C3240 固定数据分布、排序/时间/文本筛选基准、重复筛选峰值、负指数解析对照、属性 oracle 和双架构基准。
- `internal/core/result/v31_integration_test.go:20`：C3243–C3247、C3250 双架构 CSV 摘要、快照替换、无 GDI 输入、共享快照隔离、固定种子随机组合和最终性能表。
- `internal/adapters/postgres/v31_result_live_test.go:21`：C3210、C3241、C3242 的 PG15.3/PG16.3 原样数值、真库排序和独立 CSV 回读。
- `internal/adapters/postgres/v31_preview_test.go:14`：C3238 的 10000/10001 行预览上限与截断语义。
- `reports/core/v31/C31-03/checks/C3249-ui-input-types.md`：DeepSeek 排序/筛选输入类型与重复列、RowID 接线约束。

## 冻结语义复验

- 大整数、int4/int8 边界、超长指数、负零、28 位小数尾部均保持精确十进制比较；NaN/Inf 等不可解析文本统一排在有效数值之后。
- 时间按实际时刻比较；date 与无时区 timestamp 分别按日历日和墙钟处理；非法时间文本保持 UTF-8 总序。
- 文本排序按 UTF-8 字节序；contains/prefix 使用小写子串语义，等值使用简单 Unicode 折叠。
- NULL 恒为最小且只响应 null 谓词；短行缺列按 NULL，空字符串不与 NULL 混淆。
- RowID 始终为 `r<原始行号>`；稳定多键排序、连续筛选、分页和 Reset 不改变快照本体。
- 冻结旧 `Order` 后修改实时视图，CSV 仍按旧索引导出；两个 View 共享快照但顺序状态隔离。

## 性能与资源基线

固定输入：10000 行×12 列，7 数值列、1 时间列、4 文本列；NULL 单元 224、非法数值 4236、可解析时间 9900、文本单元 40000。以下为 C3250 本机 amd64、每项 3 次中位数：

| 场景 | ns/op | B/op | allocs/op | 语义摘要 |
| --- | ---: | ---: | ---: | --- |
| 纯数值排序 | 34,761,566 | 81,976 | 3 | `88152db0...7450d67` |
| 混型数值排序 | 10,148,275 | 81,976 | 3 | `2f862f2f...581cb` |
| 时间排序（重复解析） | 39,974,233 | 27,669,312 | 689,645 | `1af0a26b...ff9fc` |

- C3236：20 轮排序+筛选+分页峰值 HeapAlloc 增长 5,861,512 字节；GC 后无正向驻留增长。
- C3237：10000 个负指数值每批解析 10000 次；精确解析 554,694ns、0 allocs，big.Rat 187,345,500ns、187,595 allocs。
- C3239：未改生产热点；200 值共 40000 对与 big.Rat 比较完全一致，摘要 `c88ae549...d3f692`。
- C3240：amd64 纯数值排序 34,632,000ns、81,976B；386 为 57,909,800ns、40,992B；两者 allocs/op=3，顺序摘要一致。
- C3243：amd64/386 的 512 行顺序摘要均为 `c42a43d6...b0b446`，CSV SHA256 均为 `3e0b9a1e...4fd42`。
- 时间重复解析仍是明确分配热点；本包不把“基准暴露热点”当作已优化，也未改变语义换取性能。

## 真库与消费端

- PG15.3/PG16.3 的 `bigint/numeric` 快照文本与直接 `::text` 完全一致，保留 `1.2300`、超长数值和 NULL。
- 真库 8 行按 amount 排序的源索引均为 `[5,3,0,1,6,7,4,2]`；筛选后源索引 `[1,7]`，CSV 独立回读一致。
- 预览源 10000 行不截断；10001 行保留前 10000 行并标记 Truncated，末行索引 9999。
- `CGO_ENABLED=0` 的 Windows 消费端仅使用 `core.ResultSnapshot` 完成视图操作，无 HWND/GDI 依赖。

## 验证

- `C31-03-core-tests.jsonl`：全 Core 与 PostgreSQL 共 14 个包、547 个命名测试/子测试全部通过，0 失败。
- `C31-03-vet.txt`：`go vet` 无输出。
- `C31-03-live-build.txt`：live 标签 result/postgres 测试编译通过。
- Windows amd64/386 全程序构建成功；生产代码未变，因此候选 SHA 与 C31-02 相同：
  - amd64：`edb6db5b50d042f1280409796158274b8440d41b9009b2dad923dcef0bfb2a70`
  - x86：`d28e07468326080cc614f17cb17646a3f665c82a1ff8104ee1a34564b1beaf7a`
- 候选留在 `D:/Codes/DevOpsTool/.cache/v31-core-build/C31-03/`，未进入 Git 工作树。

## 复跑入口

```text
CGO_ENABLED=0 go test -json -count=1 ./internal/core/result -run '^TestV31C31Result$' -benchtime=100ms
CGO_ENABLED=0 go test -json -count=1 ./internal/core/result -run '^TestV31C31Performance$' -benchtime=100ms
CGO_ENABLED=0 go test -json -count=1 ./internal/core/result -run '^TestV31C31Integration$' -benchtime=100ms
CGO_ENABLED=0 GOARCH=386 go test -json -count=1 ./internal/core/result -run '^TestV31C31Integration$/^C3243$'
OPSTOOL_PG_LIVE=1 OPSTOOL_V31_RESULT_EVIDENCE=<checks目录> CGO_ENABLED=0 go test -tags=live -json -count=1 ./internal/adapters/postgres -run '^TestV31C31ResultLive$'
CGO_ENABLED=0 go test -json -count=1 ./internal/core/... ./internal/adapters/postgres -benchtime=100ms
CGO_ENABLED=0 go vet ./internal/core/... ./internal/adapters/postgres
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o <本地目录>/opstool-amd64.exe ./cmd/opstool
CGO_ENABLED=0 GOOS=windows GOARCH=386 go build -trimpath -o <本地目录>/opstool-x86.exe ./cmd/opstool
```

## 支持边界

- 基准来自本机合成宽表，不代表真实数据库网络耗时或桌面 UI 帧耗时。
- 未执行前台自动化、锁屏、RDP、真实 IME、Narrator 或实体按键验证；本包无 UI 改动。
- 未运行 `-race`；本机 Go/Windows 工具链按既有约束使用 `CGO_ENABLED=0`，且本包新增的是确定性测试与基准。
- 时间解析分配热点保留给后续优化轮次；任何优化必须先做同输入预后对照与等价属性测试。

## DevTools 参考

- R03：`internal/ui/components/datagrid_filter.go` 的 `VisibleDataIndices` 与 `internal/exportio/exportio.go` 的 `WriteAtomic`；采纳原始行/可见行分离和冻结顺序导出，未改 UI。
- R01：`internal/modules/sql_query/schema_paging.go` 的 `trimSchemaPage`；借分页边界与末页收敛用例。
- R05：`internal/modules/sql_query/query_timeout.go` 的 `beginTabRun`/`releaseTimedOutRun`；仅核对任务归属边界，本包 Core 不接管窗口过程。

## 交接

- DeepSeek 按 `checks/C3249-ui-input-types.md` 传零基 column、TypeName 和原始字符串值，不按显示名或 float64 重建请求。
- Codex 合并时无需修改公共契约；保持现有 `SortKey/Filter/RowID` API。
- 后续 C31-04 继续处理 CSV 原子提交、并发与磁盘故障；本包冻结顺序导出证据可作为前置回归。
