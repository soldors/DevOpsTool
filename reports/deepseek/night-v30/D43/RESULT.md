# D43 · SQL 模块切回焦点 · RESULT

Status: PASS

Evidence: INJECT|checks/D43-modulereturn.log

## 结论

- SQL 模块切回（`interaction_windows.go switchModule` + `saveSessionView`，本线所有权）：
  - 切走（→资产）时清理 SQL 状态：`find`（finishSQLFind）、`connPicker` 置空、pane 隐藏——**无残留查找/弹窗**（`TestN30ModuleReturnFocus`）。
  - 切回 SQL：`app.active` 会话不变、`module=SQL`、`sessionID()` 一致、pane 重新显示。
  - 会话视图（文本/选区）经 saveSessionView 保留（真实 pane 场景）。
- 结论：切回后原活动会话/编辑器/焦点归属正确、已关闭弹窗不复活——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla。

## 已验（INJECT，`checks/D43-modulereturn.log`）

- 切走清理 find/connPicker、切回 active/module/session 一致。

## 参考（R05 模块切换/焦点）

- 参考 R05 模块切回焦点；采纳：清理 SQL 临时状态、恢复活动会话/pane。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30ModuleReturnFocus' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_modulereturn_windows_test.go`（1 用例）。
