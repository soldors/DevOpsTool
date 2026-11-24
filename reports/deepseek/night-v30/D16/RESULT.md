# D16 · 紧凑布局与可见焦点 · RESULT

Status: PASS

Evidence: INJECT|checks/D16-compact.log

## 结论

- 窄窗紧凑布局（`layout_windows.go computeLayout/layoutSQL`，本线所有权）：
  - 900px(<1024 逻辑)判为 **compact**，紧凑侧栏宽 = `px(sidebarCompact)`（`TestN30CompactLayout`）。
  - 顶栏/侧栏/编辑区/结果区/状态栏**非空且在窗内**；分栏夹在编辑与结果之间。
  - 窗口按钮（最小/最大/关闭）在顶栏内可达。
- 结论：窄窗下必要控件（主题/窗口按钮/会话栏/工具栏/结果区）布局非退化、可达——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D16-compact.log`）

- compact 判定/紧凑侧栏宽、各矩形在窗内、分栏位置、按钮可达。

## 参考（R09 紧凑布局）

- 参考 R09 紧凑/焦点可达；采纳：紧凑侧栏、控件非退化、可达。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30CompactLayout' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_compactfocus_windows_test.go`（1 用例）。
