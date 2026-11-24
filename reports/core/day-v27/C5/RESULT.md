# C5 · 导出取消、超时与终态归属

Status: PASS
Evidence: BUILD|checks/c5-tests-amd64.log
Evidence: BUILD|checks/c5-tests-386.log
Evidence: BUILD|checks/c5-stress-cpu-matrix.log
Evidence: BUILD|checks/c5-stress-1cpu.log
Evidence: BUILD|checks/c5-package-amd64.log
Evidence: BUILD|checks/c5-package-386.log
Evidence: BUILD|checks/c5-vet-amd64.log
Evidence: LOCAL|checks/c5-env.txt

## 结论

C5 为阶段验收项，未发现新的生产缺陷。C2 已补齐的 Flush/Sync/Close 顺序与 context 检查通过本轮同步/异步边界测试。生产代码未在本项修改。

## 新增阶段断言

`internal/core/export/stage_boundary_test.go` 覆盖：

- 开始前已取消：`Start` 正常返回 TransferID 后发布 canceled；`StartSync` 直接返回 `ErrCanceled`；旧目标不变。
- 写入期间截止：首行进度同步点等待 context deadline，终态 `failed/ErrTimeout`，无 `.part`。
- Flush 后、Sync 前取消：异步任务 canceled，阶段不进入 Sync/Rename；立即重试成功。
- Sync 后、Close/Replace 前取消：异步任务 canceled，阶段不 Rename；立即重试成功。
- 已进入目标替换后取消：异步 `Cancel(id)` 与同步父 context 取消均让已进入提交的任务 succeeded，Outcome.TransferID 归属正确，目标为完整新文件。
- `Close` 取消活跃任务并等待其退出，终态单一 canceled，旧目标保留。

所有任务都检查旧目标哈希/内容、临时文件清理、单一终态与 TransferID。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestDay27C5' -count=1 -v   # amd64: 0
GOARCH=386 go test ./internal/core/export -run '^TestDay27C5' -count=1 -v   # 0
go test ./internal/core/export -run '^TestDay27C5' -count=100 -cpu=1,2,4   # 0
GOMAXPROCS=1 go test ./internal/core/export -run '^TestDay27C5' -count=100   # 0
go test ./internal/core/export -count=1   # amd64/386: 0
go vet ./internal/core/export   # 0
```

环境：Windows、Go 1.26.1；amd64 与 386。

## Codex 联调清单

- 前台只需按 TransferID 消费事件，不应在 Cancel 后自行改写终态。
- 提交阶段取消仍以成功提交为准，与 C2/C9 的原子替换契约一致。
