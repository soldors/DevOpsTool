# D9 · 窗口冷启动居中 · RESULT

Status: PASS

Evidence: INJECT|checks/D9-coldstart.log

## 结论

- 冷启动居中（`native_windows.go initialWindowRect`，本线所有权）：
  - 正常/负坐标/小工作区：窗口**居中**（左右中心差 ≤2px）且**完全落在工作区内**、非退化（`TestN30ColdStartCentered`）。
  - **超大小请求**夹到工作区、整体可见（`TestN30ColdStartOversize`）。
  - **最大化=工作区矩形**；**还原=初始居中矩形**在工作区内（`TestN30MaximizeRestoreRect`）。
  - 复用 `TestV801CenterInNormalArea`/`TestV801CenterInNegativeCoordArea`（正常/负坐标居中、不越界）。
- 结论：单屏/多屏（负坐标）可证路径的居中、负坐标、超大小夹取、最大化/还原矩形正确——基线正确，无产品缺陷。真实多屏实机拖动归 D26/D32 类（本项几何可证）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D9-coldstart.log`，5 PASS）

- 见上：居中(正常/负/小)、超大小夹取、最大化/还原、V801 复用。

## 口径

- `initialWindowRect(area)`：按 startSize 居中于 area、夹到 area 内；最大化用 area；还原回 initial。

## 参考（R09 窗口冷启动）

- 参考 R09 初始矩形/工作区；采纳：居中、负坐标、超大小夹取、最大化/还原。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30ColdStartCentered|TestN30ColdStartOversize|TestN30MaximizeRestoreRect|TestV801CenterInNormalArea|TestV801CenterInNegativeCoordArea' -v   # 0，5 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（正确）。新增 `cmd/opstool/ui_night30_shell_coldstart_windows_test.go`（3 用例）。
