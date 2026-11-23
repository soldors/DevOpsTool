# V1413 · 顶栏、图标、字体与真实跨 DPI · FINAL（D2411–D2460）
## 摘要
- 起始 `v14-V1413-start`=V1411-end。结论：50 轮，PASS 39 / PARTIAL 11 / BLOCKED 0。
- 环境 Win11 build26300 host~150%；真 125%/150%、多屏/负坐标、RDP、Win7 字体缺 → PARTIAL。
## 结论
- 原型锚点（760/1000/1440）、窗口居中/拖动/双击/最大化、浅深/DPI（96/120 sim/host150）、图标/字体、重绘探针（paint 0、句柄无泄漏）以 LOCAL/SIM_DPI/INJECT 验证（`shots/D2457-*.png`、`D2446-paintprobe.log`、`D2456-keyboardprobe.log`）。
## 十组 SHA
`b1c0eba 87c0b3c 5bf60a0 0388458 cee687e 188d8e3 f31223e a87edd1 6d3569e 335c917`
## 待验（PARTIAL 11 项）
- 负坐标屏（D2417/2438）、任务栏侧边（D2418）、Win7 字体回退（D2432）、真实 125%/150%（D2434/2435）、跨屏 WM_DPICHANGED（D2437）、RDP（D2441-2444）：目标环境实测。
