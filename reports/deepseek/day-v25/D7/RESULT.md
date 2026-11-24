# D7 · 紧凑窗口跨 DPI 的实际命中 · RESULT

Status: PASS

Evidence: INJECT|checks/D7-compact-dpi.log
Evidence: LOCAL|shots/D7-96.png
Evidence: SIM_DPI|shots/D7-120.png
Evidence: SIM_DPI|shots/D7-144.png

## 结论

- 紧凑尺寸（1100×720 / 1000×660 / 900×600）× 96/120/144 DPI 几何核对（`layout/chrome`，本线所有权）：
  - 顶栏、资源栏、编辑区、结果区、状态栏、分栏**矩形均非空且在窗口内**（各 9 组配置）；
  - **分栏位于编辑区下方、结果区上方**；**编辑区在资源栏右侧不重叠**；
  - **标题栏按钮（最小/最大/关闭）在顶栏内、互不重叠**；
  - 编辑区宽度随 DPI 缩放（同 1200px 窗口：96 DPI=1188px、144 DPI=852px，因控件按 1.5× 逻辑放大占用更多）。
- 96 实机 + 120/144 模拟截图归档，紧凑页标题栏/资源栏/滚动条/分栏/Scintilla 对齐一致。
- **真实缩放/RDP 重连后的前台命中**需独占前台或 RDP；本项以几何矩阵 + 模拟 DPI 覆盖（真实 RDP 单列 PARTIAL）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；96 实机 + 120/144 forcedpi 模拟。

## 已验（INJECT，`checks/D7-compact-dpi.log`，4 PASS）

- `TestD25CompactLayoutAcrossDPI`（9 配置控件在窗内/不重叠/分栏夹在编辑与结果之间/按钮不重叠）、`TestD25EditorScalesWithDPI`、`TestV801CenterInNegativeCoordArea`、`TestD54EditorRectProportionalAcrossDpi`。

## 已验（截图）

- `shots/D7-96.png`(实机)、`D7-120.png`、`D7-144.png`(模拟)——仅本应用测试窗口。

## 缺什么 / 补测

- 真实异 DPI 双屏拖动 / RDP 重连后命中（需独占前台/RDP）：记录 WM_DPICHANGED 前后窗口矩形、按钮命中、Scintilla 子窗位置；模拟缩放已归档。

## 参考（R09 窗口/UI 规范）

- 单次 DPI 缩放、紧凑布局；采纳：矩形在窗内不重叠、分栏/编辑区对齐。实际采用点：`computeLayout`/`topBarControls`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD25CompactLayoutAcrossDPI|TestD25EditorScalesWithDPI|TestV801CenterInNegativeCoordArea|TestD54EditorRectProportionalAcrossDpi' -v   # 0，4 PASS
night_capture.ps1（96/120/144 紧凑）   # 3 图
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_v25_shell_compactdpi_windows_test.go`（2 用例）。证据 1 日志 + 3 图。
