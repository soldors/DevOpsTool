# DeepSeek v31 · RESUME

## 最后一已验证检查点
- 工作树 `D:\Codes\DevOpsTool\.cache\long-run-v31\deepseek-ui` · 分支 `v31-deepseek` · 起点 `v31-baseline`=`5e55a30b`。
- **D31-01 完成**：`-Package D31-01 -RequireComplete` = `READY_WITH_GAPS 50/50 PASS=38 PARTIAL=12 BLOCKED=0`。
- 最近两个 SHA：
  - `4a968944` = 分支 HEAD = 标签 `v31-D31-01-end`（FINAL+INTEGRATION 提交）。
  - `d23b7589` = D3146–D3150 证据组提交。
- 工作树干净。

## 下一任务
- **D31-02**（轮次 D3151–D3200，SQL 编辑工作流、查找与真实 IME），start = `v31-D31-01-end`（`4a968944`）。
- 之后 D31-03（D3201–D3250）、D31-04（D3251–D3300）、D31-05（D3301–D3350）。

## 已交付（D31-01）
- 50 行 PROGRESS.csv（38 PASS/12 PARTIAL）；`reports/deepseek/v31/D31-01/{FINAL.md,INTEGRATION.md,checks/,shots/}`。
- 实际修复：`cmd/opstool/font_windows.go pickAvailable` 空栈越界 panic 守卫。
- 新增测试：`cmd/opstool/ui_v31_shell_{firstframe,frame2,titlebar,restore,fontgroup,stategroup,final}_windows_test.go`。

## 环境缺项（PARTIAL 来源，续跑可再验）
- 目标机 Win7 SP1 x64 / Win10；真实 125%/150% 缩放；异 DPI 双屏；RDP 重连；独占前台（真实双击/拖动、原生对话框、真实 IME、Narrator）。均需目标环境；已给复跑条件。

## 复跑命令（接力时）
```
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/long-run-v31/status.ps1" -Package D31-01 -RequireComplete
# 下一包：先建 start=前一包 end
git tag v31-D31-02-start v31-D31-01-end
# 每 5 轮：-Package D31-02 -RequireCheckpoint
go test ./cmd/opstool/ -json -count=1   # 证据日志(真实 Test run+pass)
go build ./...   (GOARCH=amd64/386) ; go vet ./...
```

## 关键做法（避免重复踩坑）
- 每组 5 轮同一证据提交；**组起始轮(index%5==0)的提交须包含该组所有被引用 checks 文件**；PARTIAL 行每行需**独立** evidence 文件（否则 duplicate proof）。
- PROGRESS.csv 每行 7 字段；Observation 含逗号需 CSV 引号；round 前缀 `D`。
- 每组证据 JSON 用 `go test -json -count=1`，Test 名须在该日志有 run+pass 且无 fail/cached；非测试 PASS(SIM_DPI/LOCAL/SOURCE/BUILD) 用空 Test 且文件不含 go-test 标记。
- 每包尾：FINAL.md+INTEGRATION.md 后建 `v31-<包>-end`，`-Package <包> -RequireComplete`。

## 交接
- 代码/证据/候选留本地分支，Codex 统一联审、共享接线、合并与分发。
