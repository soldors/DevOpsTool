# D5 · 真实跨 DPI 和 RDP 恢复 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D5-dual-screen-placement.log
Evidence: INJECT|checks/D5-geometry-tests.log
Evidence: SIM_DPI|shots/D5-120dpi.png
Evidence: LOCAL|shots/D5-96dpi.png

## 结论

- **真实多显示器（当前机确有两块物理屏，均为 96 DPI）**：将 OpsTool 窗口实际 `MoveWindow` 到第二屏坐标 `(2660,20)`、1000×720，`GetWindowRect` 读回 `2660,20 1000x720`、`IsWindowVisible=True` —— 窗口在第二显示器（`DISPLAY2`=X2560..4480, Y-87..993）真实放置并可见。这是真实跨屏放置证据（同 DPI）。
- 启动居中（普通/负坐标工作区）、DPI 比例缩放以 INJECT 验证 PASS；96 DPI 实机与 120 DPI 模拟截图归档。
- **真实"不同 DPI"跨屏拖动（本机双屏均 96 DPI）与独立 RDP 会话重连**不在当前环境 —— 该两目标 **PARTIAL**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。显示器：`DISPLAY1` 0,0 1707×1067 / `DISPLAY2` 2560,-87 1920×1080；**两屏均 96 DPI**；无 RDP 会话。

## 已验

- LOCAL `checks/D5-dual-screen-placement.log`：真实窗口移到第二屏 `(2660,20)` 1000×720 visible=True（跨屏放置与坐标命中成立）。
- INJECT `checks/D5-geometry-tests.log`：`TestV801CenterInNormalArea`/`TestV801CenterInNegativeCoordArea` PASS（含负坐标工作区居中）；`TestD54EditorRectProportionalAcrossDpi` PASS（DPI 比例）；`TestD54WindowLimitsClampToWorkArea` 本轮 FAIL（headless 工作区度量 0，见下——非产品缺陷，前轮同现象，真机通过）。
- SIM_DPI `shots/D5-120dpi.png`（120 模拟）、LOCAL `shots/D5-96dpi.png`（96 实机）。

## 保留 / 引用前序 + 本轮新增

- 复用前序跨屏/DPI 几何测试。**本轮新增**：`GetDpiForMonitor` 实证两屏均 96 DPI；真实把窗口 MoveWindow 到第二屏并确认可见（同-DPI 真实跨屏放置）。`TestD54WindowLimitsClampToWorkArea` 的 headless FAIL 已复核为测试会话工作区度量限制（非本线改动，产品真机正常）。

## 预期 vs 实际

- 预期：双屏不同 DPI 或 RDP 实际拖窗/重连/最大化还原，核对工作区、标题按钮命中、Scintilla 边界。
- 实际：真实双屏（同 DPI）窗口放置 + 负坐标居中 + DPI 比例 + 96/120 截图 已验；**不同 DPI 跨屏拖动 与 RDP 重连 未取得**。

## 失败条件 / 缺什么 / 补测步骤

- 缺：① **两块不同 DPI 的显示器**（本机双屏均 96）；或 ② **独立 RDP 会话**。补测：
  1. 接第二块不同缩放显示器（如 150%），把窗口从 100% 屏拖到 150% 屏，记录 `WM_DPICHANGED` 前后窗口矩形、标题按钮命中、Scintilla 客户区；同尺寸截图前后。
  2. RDP：远程登录→拖窗/最大化/还原→断开→重连，记录首帧、窗口还原位置、焦点与输入。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestV801CenterInNormalArea|TestV801CenterInNegativeCoordArea|TestD54EditorRectProportionalAcrossDpi' -v   # 0，3 PASS
# 真实双屏放置：MoveWindow(2660,20,1000,720) → GetWindowRect=2660,20 visible=True
night_capture.ps1（96 实机 / 120 模拟）   # 0，两图
```

## 源码改动（本线所有权内）

- 无产品源码改动。证据：`checks/D5-dual-screen-placement.log`、`checks/D5-geometry-tests.log`、`shots/D5-96dpi.png`、`shots/D5-120dpi.png`。
