# D8 · 真异 DPI 与远程桌面重连 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D8-geometry.log
Evidence: LOCAL|checks/D8-screens.txt
Evidence: SIM_DPI|shots/D8-120.png
Evidence: SIM_DPI|shots/D8-144.png
Evidence: LOCAL|shots/D8-96.png

## 结论

- 启动居中（负坐标工作区）、DPI 比例 INJECT PASS；96 实机 + 120/144 模拟截图归档；本会话可见 `DISPLAY1` 1707×1067（primary）单屏（本轮未接异 DPI 第二屏）。
- **真实异 DPI 双屏拖动命中 / RDP 重连后窗口工作区、控件命中、分栏、Scintilla 位置**需目标环境（异 DPI 显示器或 RDP 会话）；本会话无 → **PARTIAL**。同 DPI/单屏与模拟 DPI 已归档。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；96 实机 + 120/144 forcedpi 模拟；无 RDP、无异 DPI 第二屏。

## 已验

- INJECT `checks/D8-geometry.log`：`TestV801CenterInNegativeCoordArea`、`TestD54EditorRectProportionalAcrossDpi` PASS。
- LOCAL `checks/D8-screens.txt`：DISPLAY1 1707×1067 primary。
- SIM_DPI `shots/D8-120.png`、`D8-144.png`；LOCAL `shots/D8-96.png`。

## 缺什么 / 补测

- 异 DPI 显示器：跨 100%↔150% 拖窗，记录 WM_DPICHANGED 前后窗口矩形/按钮命中/分栏/Scintilla 子窗；RDP：登录→重连→命中/焦点。各自单列。

## 参考（R09 窗口）

- 单次 DPI 缩放；模拟 DPI 单列。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestV801CenterInNegativeCoordArea|TestD54EditorRectProportionalAcrossDpi' -v   # 0
night_capture.ps1（96/120/144）   # 三图
```

## 源码改动

- 无产品源码改动。证据 2 日志 + 3 图。
