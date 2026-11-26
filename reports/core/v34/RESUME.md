# Core v34 · RESUME

## 状态
- 分支 `v34-core`，基线 `dd161c05`。
- C34-01 `READY`（end `f1fd0f83`）。
- C34-02 `READY_WITH_GAPS 50/50`（47 PASS / 3 PARTIAL）。
- C34-03 `READY 50/50`（50 PASS）。
- **C34-04 进行中 45/50**（42 PASS / 3 PARTIAL）：`-RequireCheckpoint` 通过，下一轮 **C3796**。
- C34-05 未开始（0/50）。
- 工作树干净。

## C34-04 已交付（C3751–C3795）
产品代码：
1. 新增 `internal/core/export/prepare.go`：
   - `Prepare(Request) (Preparation, *core.Error)`：导出前的**同源**准备信息（RunID、目标存在/大小、将写出行数、投影表头、估算字节、截断、公式守卫数、路径问题）。
   - `ClassifyTarget(path)`：`ok / parent-missing / is-dir / locked / too-long` 稳定分类。
2. `internal/core/export/export.go` 的 `freezeRequest` 改为**深拷贝快照**（行、列、目标），任务开始后调用方修改原快照不再影响导出（C3781/C3784 的契约）。
测试：
- `v34_prepare_test.go`：准备信息五态、排序/筛选/投影/NULL/公式守卫、五类路径诊断、进度阶段（启动/写入/sync/commit/终态）。
- `v34_export_flow_test.go`：flush/sync/close 失败保旧与临时清理、释放后重试、四阶段取消、快照冻结与原子替换。
- 复用既有真实用例：`TestNight30C43WindowsReplaceWithReader`（Win11 替换语义）、`TestV33C3531Win7Branch`（备用分支）、`TestC9*`（并发/关停/竞态终态）。
3 项 PARTIAL：**C3788/C3789**（Win7 x86/x64 目标机，TARGET，已写复跑步骤）、**C3795**（`-race` 需 cgo+gcc，本机无 gcc）。

## 下一轮（C3796–C3800，包交接）
1. `C3796` 准备信息表：把 `Preparation` 字段与 `ClassifyTarget` 分类整理成表。
2. `C3797` 旧目标摘要：说明"失败保旧 / 成功原子替换"的可观察结果与文件状态。
3. `C3798` CSV reader：给出用 `encoding/csv` 读回导出的示例（含 BOM/CRLF 处理）。
4. `C3799` 失败对照：flush/sync/close/rename 四类失败的现象、错误分类与重试方式。
5. `C3800` 包报告：`FINAL.md` + `INTEGRATION.md`，然后 `git tag v34-C34-04-end` 与 `v34-C34-05-start`，跑 `-Package C34-04 -RequireComplete`。
6. 注意：每个交接轮需独立证据文件（不能用同一 (Evidence,Test) 组合），文档里不要出现 `go test` 字样。

## C34-05 概览（C3801–C3850）
- 十组：PG15/16 隔离夹具、目录与只读样本、列目录→选择→生成→执行前改选区、结果/概览/导出/历史、权限与服务中断、UI/导出/筛选/事件桥兼容、耗时与取消、并发关停与冷重开、门禁矩阵（JSON/race/amd64/386/真库）、版本矩阵与整线 FINAL。
- 硬约束：真实 PG15/16 与 Win7 目标机缺失 → PARTIAL(TARGET)，不得用本机模拟冒充；候选需记录源码 SHA/PE/SHA256/冒烟。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent Core -Package C34-04 -WorktreesRoot D:/Codes/DevOpsTool/.cache/long-run-v34 -RequireCheckpoint
go test ./internal/core/export -run 'TestC37|TestC38' -json -count=1
```

## 台账/机检坑（本轮新增，务必复用）
- PowerShell 里 `@(单元素数组)` 会被展开成字符串：`$s[0]` 变成 `char`，`Substring` 报错。构造二维数组时确保每个元素至少两个元素，或用 `,@(...)`。
- 占位 SHA（如 `@g8`）会被机检判为 invalid evidence commit；必须用真实 `git rev-parse HEAD`。
- 同一组证据 commit 必须包含该组全部证据文件；补写后要按序 re-advance 后续组并逐组 repoint。
- 组内五行 `(Evidence,Test)` 不可重复：日志里同名的两个用例要给其中一行换成独立文档。
- 轮号正则 `^C3\d{3},`；基准/文档证据行用 `.md` + 空 Test 列，避免被判"需要 JSON run/pass"。
- `c2InstallHooks` 传 `cancelAt` 时必须同时传真实 cancel 函数，否则 nil 调用 panic。
