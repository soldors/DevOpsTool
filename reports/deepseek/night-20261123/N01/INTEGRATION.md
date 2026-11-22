# N01 · INTEGRATION（v5 交付差异修整与顶栏验收）

## 基线与交付引用

- 起始：`night-20261123-N01-start` = `bcc994c`（= `night-20261123-deepseek-base`）
- 结束：`night-20261123-N01-end`（本包最终提交 HEAD）
- v5 快照来源：d92fa53（代码 9a84d7e）。DeepSeek 基线已预置 18 个本方源文件 + 报告，0 未提交条目。

## 本包改动（`git diff --name-status --no-renames <start>...HEAD`）

| 文件 | 说明 |
| --- | --- |
| `cmd/opstool/ui_night_sql_status_windows_test.go`（新增） | D119/D120：底栏 8 状态映射可复跑测试 `TestNightStatusBarTaskMatrix` |
| `reports/deepseek/night-20261123/N01/*` | PROGRESS.csv / FINAL.md / INTEGRATION.md / shots 证据 |

无生产源码改动：交付版 v5 结构经真实截图与探针复核稳健，未复现阻断性裁切/命中/状态缺陷，故不改绘制代码（仅新增回归测试）。

## v5 快照采收去向

- 18 个本方源文件 + v5 报告已随基线预置，N01「采纳」当前版本，无需 apply patch。
- 跨线共享文件（`interaction/font/ime/main/paint_probe`、API/SSH 接线、共享回归）未改，留 Codex 裁决。
- 构建产物（opstool_test.exe）本地生成且不入库。

## 行为与接口变化

- 无接口/动作 ID/主题令牌变化。`toolbarHeight=48`（共享）与 `sqlToolStripHeight=32`（SQL 专用）保持隔离，GLM v4 锚点测试仍通过。

## 已知共享修改与建议

- 顶栏 46（规范 52）与结果原值入口——两项偏差，建议 Codex 确认接受或指定调整。
- 未触碰 GLM 页面与其测试；六模块共用的短导航/精简底栏在本线 N01 保持，合并后需重测非 SQL 页继承。

## 合并复验

```powershell
cd D:\Codes\DevOpsTool\.cache\night-20261123\deepseek-ui
go build ./...; go vet ./...; go test ./...
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
```

## 待验 / 边界

- 待实机：真实 100/125% 系统 DPI、RDP、跨屏、Win7/Win10 独立、IME、屏幕阅读器。DPI 120/144 为模拟且受屏幕裁切。
