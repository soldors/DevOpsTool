# D10 · 真实跨 DPI 与 RDP 恢复 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D10-dual-screen.log
Evidence: INJECT|checks/D10-geometry-tests.log
Evidence: SIM_DPI|shots/D10-120dpi.png
Evidence: LOCAL|shots/D10-96dpi.png

## 结论

- **真实双屏（当前机两块物理屏，均 96 DPI）**：`DISPLAY1` 0,0 1707×1067 / `DISPLAY2` 2560,-87 1920×1080；把 OpsTool 窗口实际 MoveWindow 到第二屏 `(2660,20)`、1000×720，`GetWindowRect` 回读 2660,20 1000×720、`IsWindowVisible=True` —— 真实跨屏放置成立（同 DPI）。
- 启动居中（普通/负坐标工作区）、DPI 比例缩放 INJECT PASS；96 DPI 实机 + 120 DPI 模拟截图归档。
- **不同 DPI 跨屏拖动（两屏均 96）与独立 RDP 会话重连**不在当前环境 → **PARTIAL**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；双屏均 96 DPI；无 RDP。

## 已验

- LOCAL `checks/D10-dual-screen.log`：真实窗口移到第二屏 (2660,20) 1000×720 visible=True。
- INJECT `checks/D10-geometry-tests.log`（3 PASS）：`TestV801CenterInNormalArea`/`TestV801CenterInNegativeCoordArea`（含负坐标居中）、`TestD54EditorRectProportionalAcrossDpi`（DPI 比例）。
- SIM_DPI `shots/D10-120dpi.png`、LOCAL `shots/D10-96dpi.png`。

## 保留 / 引用前序 + 本轮新增

- 复用前序跨屏/DPI 几何。**本轮新增**：day-v19 基线复验双屏（同 DPI）真实放置 + 96/120 截图。

## 预期 vs 实际 / 缺什么

- 预期：不同 DPI 双屏或 RDP 验证跨屏/重连/焦点恢复；实际会话类型/源目标屏工作区/客户区/编辑器坐标；强制 DPI 单列。
- 实际：真实双屏（同 DPI）放置 + 负坐标居中 + DPI 比例 + 96/120 截图 已验；**不同 DPI 跨屏 与 RDP 重连 未取得**。
- 缺/补测：①第二块不同缩放显示器（如 150%）拖窗记录 WM_DPICHANGED 前后窗口矩形/按钮命中/Scintilla；②RDP 登录→拖窗/最大化/还原→断开→重连，记录首帧/还原位置/焦点。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestV801CenterInNormalArea|TestV801CenterInNegativeCoordArea|TestD54EditorRectProportionalAcrossDpi' -v   # 0，3 PASS
# 双屏放置：MoveWindow(2660,20,1000,720) -> GetWindowRect 2660,20 visible=True
night_capture.ps1（96 实机 / 120 模拟）   # 两图
```

## 源码改动

- 无产品源码改动。证据：`checks/D10-dual-screen.log`、`checks/D10-geometry-tests.log`、`shots/D10-96dpi.png`、`shots/D10-120dpi.png`。
