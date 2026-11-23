# D2 · 顶栏和真实跨屏 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D2-window-geometry-tests.log
Evidence: INJECT|checks/D2-paintprobe.log
Evidence: INJECT|checks/D2-keyboardprobe.log
Evidence: LOCAL|shots/D2-1440.png
Evidence: LOCAL|shots/D2-760.png
Evidence: SIM_DPI|shots/D2-dpi120.png

## 结论

- 启动居中（普通工作区 + **负坐标工作区**）、窄窗不越界/紧凑布局、DPI 比例缩放、窗口上限夹取工作区等以**纯几何 LOCAL/INJECT** 验证通过；顶栏/图标/焦点与原型锚点对照用当前机原生截图（1440/760/深色/120 模拟）确认；重绘/键盘探针通过。
- **真实双屏/不同 DPI 拖窗、真实 125%/150% 系统缩放、RDP** 在本机不可得（单屏 host≈150%），该部分 **PARTIAL**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；主屏 1707×1067，host DPI≈150%（96 逻辑截图 + 120 模拟）。无双屏、无 RDP。

## 已验（LOCAL/INJECT/SIM_DPI）

- `checks/D2-window-geometry-tests.log`（5 PASS）：
  - `TestV801CenterInNormalArea` / `TestV801CenterInNegativeCoordArea`：初始窗口矩形在**普通工作区与负坐标工作区**都正确居中（`initialWindowRect`）。
  - `TestD54WindowLimitsClampToWorkArea`：窗口尺寸夹取到工作区（不越界）。
  - `TestD54CompactLayoutAt1024x768`：紧凑布局（1024×768）合理。
  - `TestD54EditorRectProportionalAcrossDpi`：编辑器矩形随 DPI 比例缩放（单次换算）。
  - 另 `checks/D2-geometry-tests.log`（6 PASS，含 `TestD51FontAndIconAnchors`/`TestD51RepaintAnchor`/`TestD55IconPixelSampling`）确认字体/图标锚点、重绘锚点、图标像素采样。
- `checks/D2-paintprobe.log`：RESULT=PASS（空白悬停 0 重绘、GDI 句柄无泄漏）。`checks/D2-keyboardprobe.log`：六模块焦点链 PASS。
- 原生截图：`shots/D2-1440.png`（1440×900 常规）、`shots/D2-760.png`（760×600 紧凑）、`shots/D2-dark-1440.png`（深色）、`shots/D2-dpi120.png`（120 DPI 模拟）。与用户 HTML 原型锚点（顶栏/模块页签/侧栏/结果区导出按钮/状态栏）对照一致，无遮挡/无越界。

## 预期 vs 实际

- 预期：初始居中、空白拖动、双击最大化/还原、右侧按钮不裁切，双屏/真实 DPI 记录窗口与 Scintilla 客户区。
- 实际：居中（含负坐标）、夹取、紧凑、DPI 比例、图标/焦点/重绘均验证；**真实双屏拖动、真实 125/150% DPI、RDP 未取得**（单屏 host≈150%）。

## 失败条件 / 缺什么

- 缺：**双显示器（含不同 DPI 与负坐标屏）** + **可改系统缩放到 100/125/150% 的授权会话** + **RDP 会话**。当前机单屏、DPI 固定 host≈150%，无法做真实跨屏/多缩放实拍。

## 补测步骤

1. 双屏（或负坐标副屏）：在主屏启动窗口，实测初始居中；拖过不同 DPI 屏，记录 `WM_DPICHANGED` 前后窗口矩形与 Scintilla 客户区；右侧窗口按钮在该屏命中不裁切（附坐标）。
2. 真实 125%/150%：系统设置改缩放→重登→复测顶栏文字描边/省略、图标物理尺寸、编辑器行高；同尺寸截图前后对比。
3. RDP：远程登录→重连，记录窗口还原/标题中心/焦点与输入；断开/重连前后首帧。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestV801CenterInNormalArea|TestV801CenterInNegativeCoordArea|TestD54CompactLayoutAt1024x768|TestD54EditorRectProportionalAcrossDpi|TestD54WindowLimitsClampToWorkArea' -v   # exit 0，5 PASS
go run ./cmd/opstool -render gdi -paintprobe    # exit 0，RESULT=PASS
go run ./cmd/opstool -render gdi -keyboardprobe # exit 0，RESULT=PASS
night_capture.ps1（760/1440/dark/120dpi）        # exit 0，截图归档
```

## 源码改动

- 无产品源码改动（仅复核与取证）；无共享 diff 需交 Codex。发现的重复缩放/遮挡：本轮未复现（DPI 单次换算测试通过）。
