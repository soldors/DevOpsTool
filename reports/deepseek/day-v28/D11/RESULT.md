# D11 · 标题栏真实操作与命中 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D11-titlebar.log

## 结论

- 标题栏**命中区分**（`chrome_windows.go hitTestClient`，本线所有权）正确（INJECT，2 PASS）：
  - 主题/设置/最小/最大/关闭按钮 + 模块导航 → `hitClient`（可点控件，非拖动）。
  - 顶栏**空白拖动区**（品牌与首个模块之间）→ `hitCaption`（可拖动标题栏）。
  - 边框（非最大化）方位：左上→topLeft(13)、右边→right(11)；**最大化**时无缩放边框、标题栏左上命中 `hitCaption`。
  - 默认居中窗口几何由既有 V801 居中逻辑覆盖（负坐标/普通区）。
- **真实拖动、双击最大化/还原、最小化、关闭的实机操作**，以及**冷启动/还原矩形、标题栏图标裁切实拍**需**专用前台 + 独占桌面**；本会话桌面共用 → 真实鼠标拖动/双击链路 **PARTIAL**（命中/几何模型层已验；前台实拍单列）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI；桌面共用、无独占前台。

## 已验（INJECT，`checks/D11-titlebar.log`，2 PASS）

- `TestD28TitlebarHitRegions`（控件/导航 hitClient、空白 hitCaption）、`TestD28TitlebarBorderResize`（边框方位、最大化无边框→标题栏 hitCaption）。

## 缺什么 / 补测（PARTIAL 原因）

- 专用前台：真实拖动位移、双击最大化↔还原矩形、最小化、关闭；冷启动/还原矩形、标题栏图标裁切与可点击区实拍。记录窗口矩形前后、DPI、命中计数。

## 参考（R09 窗口/标题栏）

- 参考 R09 窗口非客户区/拖动；采纳：空白拖动区 vs 控件/导航分离、边框缩放方位、最大化无边框。实际采用点：`cmd/opstool/chrome_windows.go hitTestClient/topBarControls/topBarModules`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28TitlebarHitRegions|TestD28TitlebarBorderResize' -v   # 0，2 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（命中模型正确）。新增 `cmd/opstool/ui_v28_shell_titlebar_windows_test.go`（2 用例）。
