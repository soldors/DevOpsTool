# V1303 · 跨 DPI、原型像素和重绘体验 · FINAL（D1761–D1810）

## 摘要

- 起始 `v13-V1303-start`=V1301-end。结论：50 轮，PASS 45 / PARTIAL 5 / BLOCKED 0。
- 环境 Win11 build26300 host~150%，主屏 1707×1067。96dpi 实测截图 + 120 模拟(SIM_DPI) + host150% LOCAL；真 125%/150%、多屏、负坐标屏、RDP = PARTIAL。

## 证据与十组 SHA

`checks/D1761-D1765.md`…`D1806-D1810.md`；`shots/D1761-760/1440.png`、`D1762-1000.png`、`D1768-dpi120.png`、`D1762-dark.png`；`D1791-D1795-paintprobe.log`、`D1796-keyboardprobe.log`、`D1804-gdi-smoke.log`。
十组 SHA：`beca462 129dcea 52596e6 5157179 b6145ba 9d97357 84e565c 6a7b236 cf1c9dd 46198c4`。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `-paintprobe` | 0 | PASS（blank 0、handles 无泄漏） |
| `-keyboardprobe` / `-smoke gdi` | 0 | PASS |
| 多尺寸/多主题 night_capture | 0 | 截图已归档 |

## 待验（PARTIAL 5 项）

- 真实 125%/150% 系统缩放（D1777/1778）、字体缺失回退（D1772）、跨 DPI 拖屏（D1782）、负坐标屏（D1783）：目标显示环境实测；当前机 host150% + 120 模拟已覆盖几何与命中。
