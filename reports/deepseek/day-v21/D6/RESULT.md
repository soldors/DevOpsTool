# D6 · 跨 DPI 与远程桌面恢复 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D6-screens.txt
Evidence: INJECT|checks/D6-geometry-tests.log
Evidence: SIM_DPI|shots/D6-120.png
Evidence: SIM_DPI|shots/D6-144.png
Evidence: LOCAL|shots/D6-96.png

## 结论

- **真实双屏（同 DPI）跨屏放置**：本机两屏 `DISPLAY1` 0,0 2560×1600 / `DISPLAY2` 3840,-131 2880×1620；实际 MoveWindow 到第二屏 `3990,30`、1500×1080，`GetWindowRect` 回读一致、`IsWindowVisible=True`（`checks/D6-screens.txt`）。
- 启动居中（普通/负坐标工作区）、DPI 比例 INJECT PASS；96 实机 + 120/144 模拟截图归档（3 档）。
- **真实"不同 DPI"跨屏拖动与 RDP 重连**不在当前环境（两屏同 DPI、无 RDP）→ 该两步 **PARTIAL**；模拟 DPI 单列。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；双屏均 96 DPI；无 RDP 会话。

## 已验

- LOCAL `checks/D6-screens.txt`：真实移动到第二屏 (3990,30) 1500×1080 visible=True。
- INJECT `checks/D6-geometry-tests.log`（3 PASS）：`TestV801CenterInNormalArea`/`TestV801CenterInNegativeCoordArea`（负坐标居中）、`TestD54EditorRectProportionalAcrossDpi`（DPI 比例）。
- SIM_DPI `shots/D6-120.png`(120)、`shots/D6-144.png`(144)；LOCAL `shots/D6-96.png`(96 实机)。

## 保留 / 引用前序 + 本轮新增

- 复用前序跨屏/DPI 几何。**本轮新增**：day-v21 基线双屏真实放置 + 96/120/144 三档截图。

## 预期 vs 实际 / 缺什么

- 预期：实际异 DPI 屏幕和 RDP 重连后窗口定位/命中/会话页/Scintilla 子窗位置；无目标机先做负坐标几何覆盖。
- 实际：真实双屏（同 DPI）放置 + 负坐标居中 + 三档 DPI 截图 已验；**异 DPI 跨屏 & RDP 未取得**。
- 缺/补测：①第二块不同缩放显示器（150%）拖窗记 WM_DPICHANGED 前后窗口矩形/按钮命中/Scintilla 子窗；②RDP 登录→拖窗/最大化/还原→断开→重连，记首帧/还原位置/焦点。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestV801CenterInNormalArea|TestV801CenterInNegativeCoordArea|TestD54EditorRectProportionalAcrossDpi' -v   # 0，3 PASS
night_capture.ps1（96/120/144）   # 三图
# 双屏放置：MoveWindow(3990,30,1500,1080) -> GetWindowRect visible=True
```

## 源码改动（本线所有权）

- 无产品源码改动。证据：`checks/D6-screens.txt`、`checks/D6-geometry-tests.log`、`shots/D6-96.png`、`D6-120.png`、`D6-144.png`。
