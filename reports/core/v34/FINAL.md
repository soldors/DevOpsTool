# OpsTool v34 · Core 整线 FINAL
- 分支 `v34-core`，基线 `v34-core-baseline` = `dd161c05`。
- 250 轮：C34-01..C34-05 各 50 轮。
## 计数
| 包 | PASS | PARTIAL | BLOCKED |
| C34-01 | 50 | 0 | 0 |
| C34-02 | 47 | 3 | 0 |
| C34-03 | 50 | 0 | 0 |
| C34-04 | 47 | 3 | 0 |
| C34-05 | 46 | 4 | 0 |
| 合计 | 240 | 10 | 0 |
## 产品改动
1. `internal/core/exec/diagnostic.go`：执行阶段与错误分类、可读诊断文案（C34-02）。
2. `internal/core/result/stats.go`（新增）：`Overview/ColumnStats/BuildOverview/VisibleOverview`，只读快照统计、无数据库访问（C34-03）。
3. `internal/core/export/prepare.go`（新增）：`Prepare`/`ClassifyTarget`，导出前同源准备信息与路径分类（C34-04）。
4. `internal/core/export/export.go`：`freezeRequest` 深拷贝快照（行/列/目标），任务冻结（C34-04）。
## 证据
每包 `reports/core/v34/<包>/checks/` 内含 `go test -json` 日志、构建日志与文档；C34-05 汇总 649 pass / 0 fail。
## 未验（10 项 PARTIAL，全部环境缺项）
PG15、PG16（真实实例）；Win7 x86/x64 目标机；`-race`（缺 gcc）；真库启动入口（缺凭据）；C34-02 的 C3691/C3692/C3695。
## 交给 DeepSeek UI 的接口
- `exec.Event`/`*exec.Diagnostic`：阶段、错误分类、行数、截断；`Start/Retry/Cancel/ActiveRun`。
- `result.BuildOverview`/`(*View).VisibleOverview`：结果概要与列统计（NULL/空串/长度/数值/日期/JSON）。
- `export.Prepare`/`ClassifyTarget`：导出确认信息与五类路径诊断。
- `browse` 的 Kind/Page 与 `sqltext.Locate`：目录分页与语句定位。
## 门禁
`go test ./...`、`go vet ./...`、amd64/386 `go build ./...` 见收尾提交与 `RESUME.md`。
