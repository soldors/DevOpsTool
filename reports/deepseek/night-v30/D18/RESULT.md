# D18 · IME 组合状态隔离 · RESULT

Status: PASS

Evidence: INJECT|checks/D18-imeiso.log

## 结论

- IME 组合状态隔离（`ui_v8_sql_input_windows.go`/`interaction_windows.go applyTextToFocus` + `inputTarget`，本线所有权验证）：
  - 组合文本按 `inputTarget` 落到**当前聚焦字段**：资源搜索→`sidebarFilter`、结果筛选→`view.filter`、查找→`find.query`；**切字段不串**（三者互不影响）（`TestN30IMEFieldIsolation`）。
  - UTF-16→UTF-8 提交一次不重复、取消不提交（复用 `TestD20ImeCommitOnceNoDup`、`TestD52ImeComposeCancel`）。
- 结论：组合状态按焦点隔离、切字段不串、提交一次/取消不提交——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；注入合成消息。

## 已验（INJECT，`checks/D18-imeiso.log`，3 PASS）

- 字段隔离、提交一次、取消。

## 参考（R05 输入/IME 隔离）

- 参考 R05 IME 字段隔离；采纳：按 inputTarget 提交、切字段不串。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30IMEFieldIsolation|TestD20ImeCommitOnceNoDup|TestD52ImeComposeCancel' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_imeiso_windows_test.go`（1 用例）。
