# D10 · 实际 CJK 回退与图标对齐 · RESULT

Status: PARTIAL

Evidence: LOCAL|shots/D10-96dpi.png
Evidence: SIM_DPI|shots/D10-120dpi.png
Evidence: INJECT|checks/D10-font-geometry-tests.log

## 结论

- 当前机（Win11 26300）LOCAL 与模拟 DPI 实测：CJK 标题（订单编号/客户/状态/已支付/生产环境·orders/只读）、中英混排、等宽数字列在 **96 DPI（实机渲染）与 120 DPI（模拟）** 下均清晰无裁切，图标（主题/设置/最小最大关）位置与间距一致；浅/深主题同尺寸一致。图标锚点/像素采样/DPI 比例以 INJECT 验证 PASS。
- **目标桌面真实字体回退 + 两个真实系统 DPI 的物理像素测量（字形裁切/图标间距/运行按钮）** 需可授权的目标桌面与指定字体环境；本机无该目标环境，该实机物理测量 **PARTIAL**（模拟 DPI 单独归档，不顶替真实系统 DPI）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；host DPI≈150%；**无独立目标字体环境**；96 DPI 实机渲染 + 120 DPI 模拟。

## 已验

- LOCAL `shots/D10-96dpi.png`（1440×900 浅色）：CJK 顶栏/侧栏/列头/状态徽标与等宽数字渲染清晰；图标间距一致。
- SIM_DPI `shots/D10-120dpi.png`（1200×760，forcedpi=120 模拟 125%）与 `shots/D10-dark-96.png`（深色）：中英混排/图标/焦点在模拟 120 与深色下无裁切。
- INJECT `checks/D10-font-geometry-tests.log`：`TestD51FontAndIconAnchors`（字体/图标锚点）、`TestD55IconPixelSampling`（图标像素采样）、`TestD54EditorRectProportionalAcrossDpi`（DPI 比例）PASS。

## 保留 / DevTools 适配（R09）

- 参考 DevTools R09。落点：`font_windows.go`（字体栈/回退）、`icons_windows.go`（图标绘制/边框）、`theme_windows.go newNativePainter`（DPI 字体）、`layout`（DPI 单次换算 px=round(logical*DPI/96)）。当前机无字形裁切/图标错位缺陷。

## 预期 vs 实际

- 预期：授权目标桌面用长中英标题/标点/等宽数字，记录真实字体回退与图标边框，在两个真实系统 DPI 比较字形裁切/图标间距/运行按钮。
- 实际：当前机 LOCAL + 120 模拟 + 图标/字体几何 已验无裁切无错位；**真实目标字体回退与两个真实系统 DPI 物理测量未取得**。

## 失败条件 / 缺什么

- 缺：**授权目标桌面 + 指定中/英/等宽字体环境**，在**两个真实系统 DPI**（如真实 100% 与 125%/150%，而非 forcedpi 模拟）下采集竖标/图标/运行按钮的物理像素测量与截图。

## 补测步骤

1. 在授权目标桌面用长中英标题（含标点）与等宽数字样本启动候选。
2. 记录实际字体族（GetStockObject/字体回退）；在两个真实系统 DPI（系统设置切换）各截图并测字形裁切/图标边框间距/运行按钮。
3. 模拟 DPI（forcedpi）单独归档，与真实系统 DPI 分列。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD51FontAndIconAnchors|TestD55IconPixelSampling|TestD54EditorRectProportionalAcrossDpi' -v   # exit 0，3 PASS
night_capture.ps1（96 实机 / 120 模拟 / 深色 96）   # exit 0，三图归档
```

## 源码改动（本线所有权内）

- 无产品源码改动。证据：`shots/D10-96dpi.png`、`D10-120dpi.png`、`D10-dark-96.png`、`checks/D10-font-geometry-tests.log`。
