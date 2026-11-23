# V1207 · 原型还原、Win7 窗口与重绘缺陷收口 · FINAL（D1611–D1660）

## 摘要

- 起始 `v12-V1207-start`=`aeccc15`（=V1205-end）。结论：50 轮，PASS 43 / PARTIAL 7 / BLOCKED 0。
- 环境：Win11 内核 26300；桌面未锁屏；Win7 补丁 Go `go-win7-local-1.26.1`（go1.26.1）可用。

## 结论

- 原型锚点（760/1440）、窗口居中/拖动/双击/最小化、浅深/DPI（96/120 sim/host150）、重绘探针（blank 0、handles 104→103）、四候选构建 + 当前机 Win7 候选 GDI 冒烟 → LOCAL/INJECT/SIM_DPI/TARGET PASS。
- 独立 Win7 SP1/Win10、真实 125%、RDP、跨屏/负坐标（D1626/1627/1628/1629/1638/1639/1640）——PARTIAL。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build/vet/test` | 0 | 0 FAIL |
| `-paintprobe`（blank 0、handles 104→103） | 0 | PASS |
| `-keyboardprobe` / `-smoke gdi` / `-smoke d2d` | 0 | PASS |
| 标准 + Win7 构建 | 0 | 4 候选 |

## 证据与十组 SHA

`checks/D1611-D1615.md`…`D1656-D1660.md`、`D1646-*.log`、`D1654-*.log`；`shots/D1631-760/1440.png`、`D1632-dpi120.png`、`D1634-dark.png`。
十组 SHA：`b5fe3de ad88c0e f6b508f 1209d64 d962f27 d249070 bb1fc7c 79414fc 72256da 277713d`。

## 待验（PARTIAL 7 项）

- Win7 SP1 实机（D1626/1627/1628/1638）、独立 Win10（D1629）、真实 125%（D1632 sim 已测）、RDP（D1640）、跨屏/负坐标（D1639）：目标环境实测；四候选已构建，当前机 GDI 冒烟 PASS。
