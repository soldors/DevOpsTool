# N05 · 原生窗口、DPI 与重绘兼容 · FINAL（D171–D200）

## 摘要

- 工作树：`D:\Codes\DevOpsTool\.cache\night-20261123\deepseek-ui`，分支 `night-20261123-deepseek`
- 起始：`night-20261123-N05-start` = `06bd17c`（= N03-end）
- 结论：30 轮执行，PASS 28 / PARTIAL 2 / BLOCKED 0。窗口手势、DPI（模拟 96/120/144）、字体映射、图标缓存、重绘/句柄、键盘探针均通过；x64/x86 本机构建+哈希通过。Win7 候选（D194/D195）因 build.ps1 -Win7 与 Win7 实机不在本会话环境，记 PARTIAL（复现步骤见下）。

## 关键证据

- 环境：Win10.0.26300（Win11 内核）AMD64，Go1.26.1，本机 150%（144 DPI），屏 1707×1067。
- 字体（`shots/D181-fonts.log`）：ui=Microsoft YaHei UI、mono=Consolas、brand=Segoe UI；Microsoft YaHei 未装、Courier New 可用作等宽回退。
- 重绘（`shots/D186-paintprobe1.log`、`D186-paintprobe2.log`）：两次均 PASS；全窗重绘每次双缓冲命中；200 次空白移动 0 重绘；GDI 句柄 104→103（delta -1，无增长）。
- D2D 冒烟（`D196-d2d-smoke.log`）PASS。
- 键盘（`D191-keyboardprobe.log`）PASS：6 模块焦点链，0 空白标签。
- 截图：`D177-dpi96.png`（1440×900@96）、`D178-dpi120.png`（实际 1500×950@120 模拟）、`D179-dpi144.png`（实际 1500×1000@144 模拟）、`D182-dark.png`、`D176-compact.png`（1000×720）。
- 构建：x64 SHA256 `7ECB8A9A4C6FCB10C59ACF05767444ADE352351740452672824C079D79B75292`，x86 SHA256 `46733AADDB9BFB52689C1009602E1081C531BD542F7F361D72F25A4404B9BCE5`，exit 0。

## 测试命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0 | 通过 |
| `GOARCH=amd64 go build` / `GOARCH=386 go build` | 0/0 | 通过（哈希见上） |
| `-smoke -render gdi` / `-smoke -render d2d` | 0 | PASS |
| `-paintprobe`（×2） | 0 | PASS（句柄 -1） |
| `-keyboardprobe` | 0 | PASS |
| `OPS_DEBUG_FONTS=1` | — | 字体映射见上 |

## 待验 / PARTIAL / 待裁决

- **D194/D195 PARTIAL（Win7）**：本机 `C:\Program Files (x86)\Windows Kits\10\bin` 存在，但 `.\scripts\build.ps1 -Win7` 与 Win7 SP1 实机运行未在本会话执行。复现：`.\scripts\build.ps1 -Win7` 生成 x64/x86 候选 → 在 Win7 SP1 镜像双击走默认 GDI 冒烟。影响：Win7 加载/主题/连接/查询/取消/导出实机未验。
- 待实机：真实 100%/125% 系统 DPI、RDP、跨屏、真实 IME、屏幕阅读器。
- 无阻断；无跨线接口改动。
