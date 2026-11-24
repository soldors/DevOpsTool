# C5 · CSV 文件提交、取消与失败恢复

Status: PASS
Evidence: INJECT|checks/c5-after.log
Evidence: INJECT|checks/c5-after-386.log
Evidence: INJECT|checks/c5-package-amd64.log
Evidence: LOCAL|checks/windows-overwrite.txt
Evidence: LOCAL|checks/windows-overwrite-after.csv.b64
Evidence: BUILD|checks/c5-vet.log

## 结论

- 按现有 `Start`、`StartSync` 和 `replaceFile` 注入点完成时序验收，未发现需要修改产品源码的可复现缺陷；本项新增可复跑断言与 Windows 真实文件证据。
- 取消在最后一行进度事件后、提交前到达：终态 `canceled`，旧目标 SHA256 不变，`.part` 清理，单一终态。
- 取消在 `replaceFile` 提交后或提交函数执行期间到达：已进入提交的任务以 `succeeded` 收口，新文件保持完整；取消不会把已提交文件回滚。
- 已过期 deadline：终态 `failed` + `ErrTimeout`，旧目标不变；重命名注入失败：旧目标不变且无临时残留，立即重试成功。
- Windows 11 实际 `os.Rename` 覆盖成功，保留覆盖前文件、覆盖后真实字节的 Base64 与 SHA256；行数、字节数与 `Outcome` 一致。

## 实际环境

- Windows 11 专业版 build 26300；Go go1.26.1；amd64/x86。
- 合成快照、`t.TempDir`、真实 Windows 文件重命名；无前台或数据库依赖。

## 命令与退出码

```text
OPSTOOL_C5_EVIDENCE_DIR=<repo>/reports/core/day-v20/C5/checks go test ./internal/core/export -run '^TestC5' -count=1 -v   # amd64: 0
GOARCH=386 go test ./internal/core/export -run '^TestC5' -count=1 -v   # 0
go test ./internal/core/export -count=1   # 0
go vet ./internal/core/export   # 0
```

## 边界定义

- 提交临界点定义为调用 `replaceFile`。此前取消由现有 `ctx.Err()` 检查拦截；进入提交后允许本次提交完成并报告成功，避免删除或回滚已替换目标。
- 每个 TransferID 只观察到一个终态事件；`Close` 后任务表中无残留。

## DevTools 参考

参考 `8970b93` 的 `internal/exportio/exportio.go:WriteAtomic`、`Sink.Write`、`probeTarget`：同目录临时件、写前/提交前 context 检查、失败侧先关句柄再删除。OpsTool 现有实现满足本次功能时序；参考实现还有显式 `temp.Sync()`，本项未做断电持久性实验，因此没有无证据地改变产品源码。若联审要求 durable commit，可单独以电源故障/崩溃恢复用例裁决是否补 Sync。

## Codex 联调清单

- 产品源码本项无改动，只有 `internal/core/export/file_commit_test.go` 和证据。
- UI 取消按钮调用 `Service.Cancel` 即可获得上述边界语义；Core 未改窗口、路由或公共接口。
