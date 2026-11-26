# Core v34 · 完成态

## 状态
- 分支 `v34-core`，基线 `v34-core-baseline` = `dd161c05`。
- **250/250 轮完成**：C34-01..C34-05 各 50 轮。
- 五包机检：`READY` / `READY_WITH_GAPS`；整线 `-Agent Core -RequireComplete` = **RC 0**。
- 计数：**240 PASS / 10 PARTIAL / 0 BLOCKED**。
- 工作树干净；`v34-C34-05-end` = HEAD。

## 包结果
| 包 | 轮次 | PASS | PARTIAL |
| C34-01 | C3351–C3400 对应 v34 C3351? | 50 | 0 |
| C34-02 | C3651–C3700 | 47 | 3 |
| C34-03 | C3701–C3750 | 50 | 0 |
| C34-04 | C3751–C3800 | 47 | 3 |
| C34-05 | C3801–C3850 | 46 | 4 |

## 产品改动（4 处）
1. `internal/core/exec/diagnostic.go`：阶段与错误分类、可读诊断文案。
2. `internal/core/result/stats.go`（新增）：`Overview/ColumnStats/BuildOverview/VisibleOverview`，只读快照统计。
3. `internal/core/export/prepare.go`（新增）：`Prepare`/`ClassifyTarget`，导出准备信息与路径分类。
4. `internal/core/export/export.go`：`freezeRequest` 深拷贝快照。

## 10 项 PARTIAL（全部环境缺项）
PG15/PG16 真实实例（C3691、C3692、C3801、C3802）、Win7 x86/x64 目标机（C3788、C3789）、`-race`（C3695、C3837，缺 gcc）、真库启动入口（C3840）、审计/诊断需真实目标机的阶段对照（C3940 外）。

## 门禁（本机实测）
- `go test ./... -count=1`：全仓通过（core 子树 649 用例；全仓无 FAIL）。
- `go vet ./...` = 0。
- `go build ./...` amd64 = 0、386 = 0。

## 交给 DeepSeek UI 的接口
`exec.Start/Retry/Cancel/ActiveRun` + `*exec.Diagnostic`；`result.BuildOverview/VisibleOverview`；`export.Prepare/ClassifyTarget`；`browse` Kind/Page；`sqltext.Locate`。
