# D28 · 原型像素校准 · RESULT

Status: PASS

Evidence: INJECT|checks/D28-anchor.log
Evidence: LOCAL|shots/D28-light-normal.png
Evidence: LOCAL|shots/D28-light-compact.png
Evidence: LOCAL|shots/D28-dark-normal.png
Evidence: LOCAL|shots/D28-dark-compact.png

## 结论

- 原型锚点结构（`layout_windows.go computeLayout`，本线所有权）：深浅主题 × 常规(1400×900)/紧凑(900×600)：顶栏/资源树/编辑区/结果区/状态栏**非空且在窗内**；顶栏在上、状态栏在下、资源树在编辑左侧（`TestN30PixelAnchorStructure`）。
- **实像素截图** 4 组合归档（`shots/D28-{light,dark}-{normal,compact}.png`）供顶栏/资源树/结果区/状态栏锚点与原型对照；未发现稳定可证差异。
- 结论：锚点结构 + 4 组合实绘归档一致——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；96 DPI light/dark。

## 已验

- INJECT `checks/D28-anchor.log`（锚点顺序/在窗内）。
- LOCAL 4 shots。

## 参考（R09 原型像素/布局规范）

- 参考 R09 界面规范/原型；采纳：锚点顺序、实绘对照。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30PixelAnchorStructure' -v   # 0，PASS
night_capture.ps1（4 组合）   # 4 图
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_pixelcheck_windows_test.go`（1 用例）+ 4 图。
