# N09 · INTEGRATION（SQL 与公共外壳交付前验收）

## 基线与交付引用

- 起始：`night-20261123-N09-start` = `7de66f2`（= N07-end）
- 结束：`night-20261123-N09-end`（本包最终提交 HEAD）
- 全线基线：`night-20261123-deepseek-base` = bcc994c

## 五包交付索引

| 包 | start | end | 报告 |
| --- | --- | --- | --- |
| N01 | bcc994c | bd6fb18 | `reports/deepseek/night-20261123/N01/` |
| N03 | bd6fb18 | 06bd17c | `reports/deepseek/night-20261123/N03/` |
| N05 | 06bd17c | e5bc355 | `reports/deepseek/night-20261123/N05/` |
| N07 | e5bc355 | 7de66f2 | `reports/deepseek/night-20261123/N07/` |
| N09 | 7de66f2 | 本包 HEAD | `reports/deepseek/night-20261123/N09/` |

## 本包改动

| 文件 | 说明 |
| --- | --- |
| `reports/deepseek/night-20261123/N09/PROGRESS.csv`、`FINAL.md`、`INTEGRATION.md` | 30 轮进度与报告 |
| `reports/deepseek/night-20261123/N09/shots/*` | 状态矩阵截图 + 冒烟/探针/构建哈希日志 |
| `reports/deepseek/night-20261123/N09/checks/night_capture.ps1` | 截图辅助 |

全线唯一生产代码改动：`cmd/opstool/ui_night_sql_status_windows_test.go`（N01 新增，底栏状态矩阵测试）。其余五包为验证与证据，未改绘制/交互生产代码。

## 稳定接口核对

- `nativePainter`、`colorToken`、`paintModule`、`paintHistoryTable`、`drawPlusGlyph`、`drawChevron`、`drawSearchGlyph`、`hitRegistry`、动作 ID 均沿用；SQL action ID 15 个稳定；`toolbarHeight=48`（共享）与 `sqlToolStripHeight=32`（SQL 专用）隔离，GLM v4 锚点测试通过。

## Codex 合并后重跑清单（按风险）

1. 两线合并后六模块 × 两主题 × 紧凑（1000×720）× x64/x86 构建 + GDI/D2D 冒烟。
2. `go test ./...` 全量（162+ 项）+ `-paintprobe`/`-keyboardprobe`。
3. 非 SQL 页面继承短导航/精简底栏后的视觉复核（GLM 页）。
4. Win7 候选 `build.ps1 -Win7` 构建 + Win7 SP1 实机冒烟（本线 D194/D195/D243 PARTIAL）。

## 仅需 Codex 的下一步

- 裁决：顶栏 46；结果原值入口；全局无障碍（UIA/MSAA）公共外壳接入。
- 实机补齐：真实 100/125% DPI、RDP、跨屏、真实 IME、屏幕阅读器、Win7/Win10 独立。

## 范围洁净

`git diff --name-only night-20261123-deepseek-base -- cmd/ internal/` 仅含本线文件；无构建产物入库；工作树干净。
