# D8 · 标题栏显示及热区 · RESULT

Status: PASS

Evidence: INJECT|checks/D8-titlebar.log

## 结论

- 标题栏显示/热区（`chrome_windows.go hitTestClient/topBarControls/topBarModules`，本线所有权）：
  - 主题/设置/最小/最大/关闭 + 模块导航 → `hitClient`（可点控件），且**在顶栏矩形内不越界**（不裁剪）（`TestN30TitlebarHit`）。
  - **空白拖动区**（首个模块左侧）→ `hitCaption`（可拖动）。
  - 边框缩放方位：左上=13(topLeft)、右=11(right)；**最大化无边框**、角落命中 `hitCaption`（`TestN30TitlebarBorder`）。
- 实机非客户区点击/拖动（真实 WM_NCHITTEST/拖动/双击最大化）需专用前台；本项 INJECT 命中模型层。真实输入归 PARTIAL（D47/实机）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D8-titlebar.log`，2 PASS）

- 控件/导航 hitClient 且不越界、空白 hitCaption、边框方位、最大化无边框。

## 口径

- `hitTestClient`：非客户边框→resize方位；顶栏内控件/导航→hitClient；顶栏空白→hitCaption。控件/模块矩形由 `topBarControls/topBarModules` 计算。

## 参考（R09 标题栏/热区）

- 参考 R09 标题栏/非客户区；采纳：控件 vs 空白拖动分离、边框方位、最大化无边框。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30TitlebarHit|TestN30TitlebarBorder' -v   # 0，2 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（命中正确）。新增 `cmd/opstool/ui_night30_shell_titlebar_windows_test.go`（2 用例）。
