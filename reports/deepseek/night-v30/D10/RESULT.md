# D10 · DPI 变化的同帧一致性 · RESULT

Status: PASS

Evidence: INJECT|checks/D10-dpi.log

## 结论

- **复现并修复负坐标布局退化**（`layout_windows.go computeLayout`，本线所有权）：
  - **修前**：以客户区左上为 (0,0) 但右侧/底部用**绝对坐标** `rect.Right/rect.Bottom`。负坐标显示器（`rect.Left=-1920`）下 `body.Right` 为负 → 编辑区**负宽**退化。
  - **修后**：按宽高 `w/h` 从原点构建布局——**平移不变**（负坐标与原点同尺寸编辑区宽度一致）。
- 96/120/144/192 各 DPI 同帧一致性（INJECT，3 PASS）：
  - `TestN30DPISameFrame`：标题栏/编辑区/结果区/分栏在窗内、非空、分栏夹在编辑与结果之间、窗口按钮在顶栏内不重叠（四档）。
  - `TestN30DPINegativeInvariant`：负坐标平移不变（修复负宽）。
  - `TestN30DPIPxMonotonic`：px(100) 随 DPI 单调（只缩放一次）。
- 全 `cmd/opstool` 回归 23.8s 通过。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；模拟 DPI（构造 painter）。

## 已验（INJECT，`checks/D10-dpi.log`，3 PASS）

- 见上：四档同帧、负坐标平移不变、px 单调。

## 修复前后

- 修前：负坐标 body 绝对坐标 → 负宽/负高退化。
- 修后：宽高从原点布局，平移不变；各 DPI 同帧收敛。

## 参考（R09 DPI/几何）

- 参考 R09 单次 DPI 缩放、客户区相对坐标；采纳：宽高布局、px 单调、分栏/按钮同帧。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30DPISameFrame|TestN30DPINegativeInvariant|TestN30DPIPxMonotonic' -v   # 0，3 PASS
go test ./cmd/opstool/   # 0，ok 23.8s
```

## 源码改动（本线所有权）

- `cmd/opstool/layout_windows.go`：computeLayout 以宽高从原点布局（修复负坐标退化）。
- 新增 `cmd/opstool/ui_night30_shell_dpi_windows_test.go`（3 用例）。
