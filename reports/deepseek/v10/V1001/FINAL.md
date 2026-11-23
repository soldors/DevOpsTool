# V1001 · 窗口壳层、DPI 与原型校准 · FINAL（D961–D1010）

## 摘要

- 工作树：`…\long-run-v10\deepseek-ui`，分支 `v10-deepseek`；起始 `v10-V1001-start` = `03625d9`（= `v10-ui-baseline`，源基线 `0d3570f` 为祖先）
- 结论：50 轮，PASS 42 / PARTIAL 8（多屏/RDP/Win10/Win7 环境缺失）/ BLOCKED 0。
- **环境（本轮优势）**：桌面**未锁屏**，真实前台截图可用（LOCAL 层有效证据），OS=Windows 10.0.26300（Win11 内核），本机系统 DPI 150%(144)。

## 参考出处（R09）

- DevTools `internal/ui/theme/palette.go`/`size.go`（语义令牌/尺寸）、`layout/shell.go` `layoutWindowButton`（窗口按钮测量）、`cmd/studio/window_transitions_windows_test.go` `TestNativeWindowTransitions`。
- 采纳：语义令牌 + 窗口按钮测量 + 真实窗口转换测试法。手法差异：OpsTool 自绘 GDI 顶栏用 `hitTestClient`（caption=2 vs client），以像素矩形覆盖按钮；外观按用户 HTML。

## 命令与退出码（同一 HEAD, Win11 内核 AMD64, Go1.26.1）

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` | 0 | — |
| `go test ./...` | 0 | 0 FAIL |
| `-smoke -render gdi` / `-smoke -render d2d` | 0/0 | PASS |
| `-paintprobe` | 0 | PASS（blank 200 delta=0；gdi-handles 104→103） |
| `-keyboardprobe` | 0 | PASS（6 模块 0 空白标签） |
| `OPS_DEBUG_FONTS=1` | — | brand=Segoe UI / mono=Consolas / ui=YaHei UI |

## 证据与十组 SHA

`checks/D961-D965.md`…`D1006-D1010.md`；`shots/D964-1440-light.png`、`D964-1000-light.png`、`D965-1440-dark.png`、`D973-oversize.png`、`D976-dpi120.png`、`D976-dpi144.png`；`D986-paintprobe.log`、`D1007-*-smoke.log`、`D1008-keyboardprobe.log`、`D981-fonts.log`、`D966-D970-captionhit.log`。
十组 SHA：`da93388`(D961-965) `966e696`(D966-970) `3a32d30`(D971-975) `5baf490`(D976-980) `780e01d`(D981-985) `88c7bf5`(D986-990) `72056a5`(D991-995) `406fbd6`(D996-1000) `b928a4b`(D1001-1005) `925ab8e`(D1006-1010)。

## 待验（PARTIAL / 复现）

- **D996–D1000**：多屏/混合 DPI/RDP——接第二块不同 DPI 显示器拖动跨屏；或 mstsc RDP 登录/重连。
- **D1002–D1004**：独立 Win10 / Win7 SP1 标题栏手势与 GDI 顶栏（Win7 候选构建见 V1009）。
- 真实系统 100%/125% 系统缩放（本机固定 150%，96/120/144 为 `-forcedpi` 模拟）。
