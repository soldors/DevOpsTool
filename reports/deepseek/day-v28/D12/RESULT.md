# D12 · DPI 变化时几何与焦点收敛 · RESULT

Status: PASS

Evidence: INJECT|checks/D12-dpi-geometry.log

## 结论

- **复现并修复负坐标显示器布局退化**（`layout_windows.go computeLayout`，本线所有权）：
  - **修前**：`computeLayout` 以客户区左上为 (0,0) 但右侧/底部用**绝对坐标** `rect.Right/rect.Bottom`。当窗口位于**负坐标显示器**（`rect.Left=-1920`）时，`body.Right=-400` → 编辑区宽度 **-692（负宽）**，布局退化。
  - **修后**：以宽高 `w=rect.Right-rect.Left, h=rect.Bottom-rect.Top` 从原点构建布局——**平移不变**（负坐标与原点同尺寸编辑区宽度一致），命中/绘制按客户区相对坐标。
- **各 DPI(96/120/144/192) 几何收敛**（INJECT，3 PASS）：
  - `TestD28DPIGeometrySameFrameScale`：标题栏/编辑区/结果区/分栏在窗内、非空、分栏夹在编辑与结果之间、窗口按钮在顶栏内不重叠——四档 DPI 均通过。
  - `TestD28DPINegativeAndSmall`：负坐标**平移不变**（修前负宽 -692→修后与原点一致 1228）、小工作区不反向。
  - `TestD28DPIPxMonotonic`：px(100) 随 DPI 单调递增。
- 全 `cmd/opstool` 回归 23.5s 通过（负坐标修复无副作用）。
- **真实 `onDpiChanged(WM_DPICHANGED)` + 系统建议矩形 + 重建字体在实机多屏的拖动**需专用前台（PARTIAL，实机多屏见 D32）；本项覆盖几何模型 + 负坐标幂等。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI；模拟 DPI（96/120/144/192 构造 painter）。

## 已验（INJECT，`checks/D12-dpi-geometry.log`，3 PASS）

- 见上：四档几何收敛、负坐标平移不变、px 单调。

## 修复前后

- 修前：负坐标显示器 body 以绝对 Right/Bottom 计算 → 负宽/负高、控件退化。
- 修后：按宽高从原点布局，平移不变；各 DPI 同帧缩放收敛。

## 缺什么 / 补测（PARTIAL 部分）

- 专用前台真实 WM_DPICHANGED（跨 100%↔150% 拖动）：记录建议矩形、重建字体前后、子窗对齐与命中；实机多屏归 D32。

## 参考（R09 窗口/DPI）

- 参考 R09 单次 DPI 缩放、客户区相对坐标；采纳：宽高布局（平移不变）、px 单调、分栏/按钮同帧。实际采用点：`cmd/opstool/layout_windows.go computeLayout`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28DPIGeometrySameFrameScale|TestD28DPINegativeAndSmall|TestD28DPIPxMonotonic' -v   # 0，3 PASS
go test ./cmd/opstool/   # 0，ok 23.5s（无回归）
```

## 源码改动（本线所有权）

- `cmd/opstool/layout_windows.go`：`computeLayout` 以宽高从原点布局（修复负坐标退化）。
- 新增 `cmd/opstool/ui_v28_shell_dpi_geometry_windows_test.go`（3 用例）。
