# D32 · 真实异 DPI 和 RDP 重连 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D32-dpigeom.log

## 结论

- 新基线 `0b2610c` 复跑确定性 DPI 几何（followup）：负坐标居中、DPI 比例、工作区夹取 PASS（`TestV801CenterInNegativeCoordArea`/`TestD54EditorRectProportionalAcrossDpi`/`TestD54WindowLimitsClampToWorkArea`）——模拟/单屏几何确定性已验。
- **真实异 DPI 双屏拖动切换 + RDP 断开重连**需不同类型缩放显示器与授权 RDP 会话；本会话无 → **PARTIAL**（确定性几何已备，实机单列）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；单屏 96 DPI；无 RDP。

## 双 SHA

- 产品/测试（followup）：`467b36f`（基于 `0b2610c`）。
- 报告/证据（原线）：本项提交。

## 缺什么 / 最短复现

- 异 DPI 显示器拖动记 WM_DPICHANGED 前后窗口矩形/命中/分栏/Scintilla；RDP 登录→断开→重连记字体/分栏/光标/命中。复跑：`go test ./cmd/opstool/ -run 'TestV801CenterInNegativeCoordArea|TestD54EditorRectProportionalAcrossDpi' -v`。

## 源码改动

- 无（复用既有几何用例）。
