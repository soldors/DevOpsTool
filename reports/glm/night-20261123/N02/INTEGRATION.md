# N02 · 集成契约（G111–G140）

## 审查边界

- start：`night-20261123-N02-start`（`953467d`）；end：`night-20261123-N02-end`（见 tags）。
- 审查命令：`git diff --name-status --no-renames night-20261123-N02-start...night-20261123-N02-end -- cmd/opstool`

## 文件清单（start...end）

| 文件 | 状态 | 说明 |
| --- | --- | --- |
| `cmd/opstool/paint_api_windows.go` | 修改 | 请求行阶梯收缩（268/236/216/196 四档）+ URL 压缩保留 8lp 间隙、0 宽撤下命中 |
| `cmd/opstool/paint_modules_impl_windows.go` | 修改 | 新增 traceToolbarRects/auditToolbarRects（省略优先级），paintTrace/paintAudit 接用 |
| `cmd/opstool/ui_night_modules_n02_windows_test.go` | 新增 | 14 个夜间回归：headless paint 命中测试范式（paintHover + 空 DC） |
| `cmd/opstool/ui_v4_modules_api_row_windows_test.go` | 修改 | 窄面板断言更新为阶梯收缩锚点（本方测试，契约允许） |
| `cmd/opstool/ui_v5_modules_windows_test.go` | 新增（v5 采收） | 来源 `2027cae` |
| `cmd/opstool/ui_v5_modules_assets_windows.go` | 修改（v5 采收） | assetCardGrid 提取，来源 `2027cae` |
| `reports/glm/night-20261123/N02/**` | 新增 | PROGRESS.csv / FINAL / INTEGRATION / checks / shots |

## v5 快照采收去向

见 `checks/G139-harvest-status.md`：种子 10 路径直接可用；快照后新增 2 源文件采纳（`2027cae`）；v5 报告留旧分支参考；8 共享文件噪声跨线待裁决；`opstool.exe` 构建产物不接入。

## 行为与接口变化

- **行为修复**（不破坏 v5 契约）：
  1. API 请求行窄面板阶梯收缩 — 保存按钮从「<268 不可达」改为「阶梯收缩至 196，以下才隐藏」；≥328 锚点与 G84 一致（96/URL≥60/84/64）。
  2. URL 压缩保留 8lp 间隙；0 宽时命中/焦点撤下。
  3. 追踪工具条省略优先级（标注→搜索→门槛），审计搜索收缩下限 160。
- **接口**：无新增动作 ID；无签名变化；`traceToolbarRects`/`auditToolbarRects` 为本方局部助手。
- **测试范式**：headless paint 命中测试（`nightPaintWindow()` = makeAnchorWindow + paintHover 初始化 + dc=0）可复用于 N04/N06/N08/N10。

## 已知共享修改与建议（Codex 裁决）

1. `interaction_windows.go` dispatch 增加（G132 PARTIAL 的最小改法，各 3 行）：
   ```go
   case "inv-kind-pick":
       d.app.inventory.kind = a.a
       d.invalidate()
   case "inv-env-pick":
       d.app.inventory.env = a.a
       d.invalidate()
   ```
2. `onMouseWheel` 资产网格滚动路由（建议动作 `asset-grid-scroll`，触发矩形=资产网格区）。
3. 8 个共享文件 gofmt+CRLF 噪声（v5 遗留）裁决；夜间种子已取基线版本。
4. 深色 paintprobe 基线 FAIL → 夜间 PASS 的归因复核（页头移除减少悬停重绘）。

## 复验命令（Codex 复制即用）

```powershell
cd D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui
go build ./... ; go vet ./... ; go test ./...
go run ./cmd/opstool -render gdi -smoke
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
go run ./cmd/opstool -render gdi -theme dark -paintprobe
git diff --name-status --no-renames night-20261123-N02-start...night-20261123-N02-end -- cmd/opstool
```
