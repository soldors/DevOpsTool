# D17 · 关闭与重开多会话 · RESULT

Status: PASS

Evidence: INJECT|checks/D17-closereopen.log

## 结论

- 关闭与重开多会话（`interaction_windows.go removeQuerySession` + `ops_windows.go onRunEvent` 归属 + `editor.NewPane`，本线/共享语义验证）：
  - 交错关闭**活跃(中间)**会话：会话数-1、活动回落邻居且有效（`TestN30CloseReopenMultiSession`）。
  - 后台运行中会话的迟到终态按 sessionID+runID 归属、不串其他会话（`lateEventBelongsTo`）。
  - **重开新会话** + 新建编辑器 pane：新 HWND 有效、独立归属。
- 结论：关闭活跃/后台/运行中会话后活动合法、迟到终态不串、重开 pane 有效——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla；mock 执行。

## 已验（INJECT，`checks/D17-closereopen.log`，1 PASS）

- 关活跃回落、迟到归属、重开 pane 有效。

## 参考（R05 会话生命周期）

- 参考 R05 会话关闭/重开；采纳：邻居回落、迟到归属、pane 重建。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30CloseReopenMultiSession' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_closereopen_windows_test.go`（1 用例）。
