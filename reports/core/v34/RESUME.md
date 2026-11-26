# Core v34 · RESUME

## 状态
- 分支 `v34-core`，基线 `dd161c05`。
- **C34-01 完成**：`READY` end `f1fd0f83`。
- **C34-02 完成**：`READY_WITH_GAPS 50/50 PASS=47 PARTIAL=3`。
- **C34-03 完成**：`READY 50/50 PASS=50 PARTIAL=0`，end = `v34-C34-03-end`（= `v34-C34-04-start`）。
- **累计 150 / 250 轮**；C34-04、C34-05 未开始 → 下一轮 **C3751**。
- 工作树干净。

## C34-03 交付摘要
- 新增 `internal/core/result/stats.go`：
  - `BuildOverview(*core.ResultSnapshot) Overview`：只读快照统计（行数/列数/截断/抽样标记 + 逐列 Nulls/Empty/MaxTextLen/Numeric/NumericBad/Dated/JSONValid/Sample），**无数据库访问**。
  - `(*View).VisibleOverview()`：按筛选/排序后的可见行统计。
  - 列身份：`Name`，重名时 `名称#列序`。
- 测试：`v34_overview_test.go`（C3701–C3710）、`v34_stats_test.go`（C3711–C3725）、`v34_isolation_test.go`（C3726–C3740，含 5 个 benchmark）。
- 性能实测（50 次）：1k×8 = 587µs/op；10k×12 = 8.35ms/op；混合 2k×6 = 1.04ms/op；超长字段 2k×4 = 18.3ms/op；重复读取 1k×8 = 669µs/op。
- 消费语义与 UI 接口说明：`checks/C3746-scope.md`…`C3750-package.md`、`FINAL.md`、`INTEGRATION.md`。

## 下一包 C34-04（C3751–C3800，导出准备/进度/可解释失败）
1. 读 `tasks/long-run-v34/C34-04.md` 十组：导出准备、独立排序/筛选/投影、路径异常、进度事件、失败与重试、取消保旧、换代与重命名、Win11 扩展替换、C3788/C3789 Win7 目标机、并发与包报告。
2. 代码位置：`internal/core/export/`（Core 所有权）；先看现有 `export` 包的 Writer/参数结构，再补“导出准备信息”接口（目标路径、行数、列投影、快照 RunID、临时文件名）。
3. **C3788/C3789 必须记 PARTIAL(TARGET)**：本机无 Win7 x86/x64 目标机，写清已验层级与最短复跑命令，不得用本机模拟冒充。
4. 复用可注入入口：`exportDialogTarget`（UI 侧）与 Core 的临时目录参数；失败注入用只读目录/锁文件。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent Core -Package C34-04 -WorktreesRoot D:/Codes/DevOpsTool/.cache/long-run-v34 -RequireCheckpoint
go test ./internal/core/export -run 'TestC37|TestC38' -json -count=1
```

## 台账/机检坑（C34-03 踩到，务必复用）
- 轮号正则 `^C3\d{3},`；组内 `(Evidence,Test)` 不得重复。
- benchmark 行不能用 Benchmark 名充当 Test：改为每轮一个 `.md` 文档 + 空 Test 列，或真实 Test 名。
- 证据路径拼接别重复前缀（曾出现 `checks/CC3736-bench.md`）。
- 文档里不要出现 `go test` 字样。
- 补写前面组后必须按序 re-advance 并逐组 repoint。
- PowerShell 单引号里 `'1'` 会破坏 replace：Go 文件优先用 edit 工具。
- `core.Column` 无 Key、`core.Cell` 无 Null：用 `Name` / `Value == nil`；`SortKey` 是 `{Column, Desc}`；比较符是 `OpEq/OpGt/OpContains/...`。
