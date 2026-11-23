# V609 · 原生窗口兼容与交付验收 · FINAL（D381–D410）

## 摘要

- 工作树：`…\long-run-v6\deepseek-ui`，分支 `v6-deepseek`
- 起始：`v6-V609-start` = `580497b`（= V607-end）
- 结论：30 轮，PASS 25 / PARTIAL 5（D387 RDP/跨屏、D391 Win7 旧系统、D394 真实剪贴板、D398 Win7 SP1、D399 Win10 独立）/ BLOCKED 0。均为环境缺失待实机。

## 五包 150 轮总览（本线）

| 包 | 轮次 | PASS | PARTIAL | BLOCKED |
| --- | --- | --- | --- | --- |
| V601 | D261–D290 | 30 | 0 | 0 |
| V603 | D291–D320 | 30 | 0 | 0 |
| V605 | D321–D350 | 30 | 0 | 0 |
| V607 | D351–D380 | 28 | 2（D372 Win7、D374 读屏） | 0 |
| V609 | D381–D410 | 25 | 5（D387/391/394/398/399） | 0 |
| 合计 | 150 | 143 | 7 | 0 |

## 命令与退出码

| 命令 | 退出码 | 关键输出 |
| --- | --- | --- |
| `go build ./...` | 0 | — |
| `go vet ./...` | 0 | — |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` | 0 | PASS |
| `-smoke -render d2d` | 0 | PASS |
| `-paintprobe` | 0 | PASS（blank-moves=200 delta=0；gdi-handles 104→103） |
| `-keyboardprobe` | 0 | PASS（SQL 28 焦点区、0 空标签） |
| `GOARCH=amd64/386 go build` | 0/0 | x64 `622CF5..3F832A`；x86 `4577B2..D2BC2D` |

## 样本与锚点（Win11 内核 AMD64, Go1.26.1, 本机 150%）

- `shots/D383-760.png`（760×600：紧凑侧栏 208、标签溢出 ‹›、执行/停止/连接/结果可达）
- `shots/D383-1000.png`、`shots/D383-1440.png`（1000×720、1440×900 常规）
- `shots/D384-dpi144.png`（1000×720@144 模拟，实 1500×1000）
- `shots/D382-dark.png`（深色 1440×900）
- 锚点（逻辑）：顶栏 46、会话条 40、SQL 工具行 32（共享 48）、侧栏 268/208、状态栏 28、行高 34、详情 320、圆角 6/8。

## 五包源码与证据摘录

- V601：`ui_v6_sql_objactions_windows.go`、`ui_v6_sql_connpicker_windows.go`（+tests）——对象搜索闭环、连接下拉。
- V603：`ui_v6_sql_grid_windows_test.go`——列宽/滚动/排序/分页回归。
- V605：`ui_v6_sql_find_windows.go`（+test）、`internal/editor` `Pane.SetSelection`——编辑器轻量查找。
- V607：`ui_v6_a11y_windows.go`（+test）——可访问树最小原型 + 客户端 dump。
- V609：交付样本矩阵、双架构构建、探针、本报告。

## 待实机清单（PARTIAL / 复现）

- **D387**：RDP/跨屏——在 RDP 会话与多屏下运行 `-render gdi`，核对窗口位置/裁切/焦点。
- **D391/D398**：Win7——`.\scripts\build.ps1 -Win7` 产 x64/x86 候选 → Win7 SP1 镜像启动、字体回退、图标边缘、查询/取消/导出冒烟。
- **D394**：真实剪贴板——授权交互桌面运行，选中结果行点「复制本行原值」/Ctrl+C，粘贴核对成功与占用失败反馈。
- **D399**：Win10 独立——窗口/字体/输入复验。
- 另：V607 D372（Win7 首次启动/客户端枚举）、D374（真实读屏）、D375（MSAA 评估）。

## 环境区分

- 模拟 DPI（`-forcedpi` 96/120/144）与本机实跑（GDI/D2D 冒烟、探针）已记录；真实系统缩放、Win7/Win10、RDP、跨屏、真实 IME/读屏、真实剪贴板——待实机。
