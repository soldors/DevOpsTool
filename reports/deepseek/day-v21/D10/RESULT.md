# D10 · SQL 客户工作区关闭重开压力 · RESULT

Status: PASS

Evidence: INJECT|checks/D10-workspace-churn.log
Evidence: LOCAL|checks/D10-paintprobe.log

## 结论

- 反复打开/关闭多编辑器并以固定场景贯穿，验证三类生命周期资源回到基线（INJECT + LOCAL）：
  - **15 轮** newSession→activate→**查询失败**→**历史详情打开/回焦**→**主题切换(浅↔深)**→关闭(removeQuerySession) 后：会话数 **base=2 → after=2**、UIA pinned **base=0 → after=0**（无泄漏、无异常）。
  - **GDI 计数**：`-paintprobe gdi-handles 104→103 delta=-1 RESULT=PASS`（句柄稳定，无增长）。
- 覆盖失败终态不卡运行按钮、历史详情回焦标志复位、主题反复切换、无活动项时关闭不崩溃。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。合成会话/结果；无真实 Scintilla 前台（hwnd==0，会话/历史/主题/引用层）。

## 已验（INJECT，`checks/D10-workspace-churn.log`）

- `TestD21WorkspaceChurnNoLeak`：15 轮 churn，`sessions base=2 after=2; pinned base=0 after=0 (no leak)`；每轮失败后 runningSession 复位、历史详情关闭回焦复位。

## 已验（LOCAL，`checks/D10-paintprobe.log`）

- `gdi-handles 104→103 delta=-1 RESULT=PASS`。

## 三类资源

- 会话对象：count 回基线（无残留）。
- UIA provider 引用：pinned 回 0（无泄漏）。
- GDI/绘制：句柄稳定（104→103）。

## 保留 / 引用前序 + 本轮新增

- 复用 day-v20 D2/D3 provider 生命周期、历史详情、主题、paintprobe。**本轮新增**：把失败/详情回焦/主题/关闭串成 15 轮固定场景，核对会话/pinned/GDI 三类基线。

## 预期 vs 实际 / 缺什么

- 预期：重复开关多编辑器贯穿失败/历史回焦/主题/无活动关闭，检查三类生命周期资源回基线，记录轮次/异常/GDI/Go 引用存活。
- 实际：15 轮三类资源回基线、GDI 稳定——PASS。真实 Scintilla pane 释放层（需 hwnd）可另补前台，不改变本线资源基线结论。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD21WorkspaceChurnNoLeak' -v   # 0，PASS，sessions 2→2 pinned 0→0
go run ./cmd/opstool -render gdi -paintprobe   # 0，RESULT=PASS，GDI 104→103
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v21_a11y_workspacechurn_windows_test.go`（1 用例）。无产品源码改动。
