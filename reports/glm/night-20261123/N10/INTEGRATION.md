# N10 · 集成契约（G231–G260）

## 审查边界

- start：`night-20261123-N10-start`（= N08-end `27e85f2`）；end：`night-20261123-N10-end`。
- 审查：`git diff --name-status --no-renames night-20261123-N10-start...night-20261123-N10-end -- cmd/opstool`

## 文件清单

| 文件 | 状态 | 说明 |
| --- | --- | --- |
| `cmd/opstool/ui_night_modules_n10_windows_test.go` | 新增 | 13 个交付前终验（闭环走查/三态/紧凑焦点/接线现状/文案回潮/断言保留/所有权） |
| `reports/glm/night-20261123/N10/**` | 新增 | PROGRESS.csv / FINAL / INTEGRATION / checks(1 汇总) / shots(14) |

**本包产品代码零改动**（纯验收包）。

## 行为与接口

- 无新增动作 ID/签名/行为变化。
- 记录的实现事实：demo SFTP 目录导航按 `mockDirEntries` 重灌条目（进入不存在目录清空列表）——仅 Demo 行为，live 走真实 listing。

## 合并顺序与最小接线（最终版）

1. Codex：`interaction_windows.go` 加 `inv-kind-pick`/`inv-env-pick` dispatch（2 case，代码见 N02 INTEGRATION）。
2. Codex：`paint_grid_windows.go:491` histrow add→addFocus（1 行）。
3. Codex：`onKeyDown` Enter 白名单加 `api-reqtab`（1 行）。
4. Codex：`onMouseWheel` 资产滚动路由（可选增强）。
5. 共享文件 gofmt 噪声裁决；深色 paintprobe 归因复核（可选）。
6. 五包 end 引用按 N02→N04→N06→N08→N10 顺序可追溯（每包 start = 前包 end）。

## 复验命令

```powershell
cd D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui
go test ./cmd/opstool/ -run "TestN10" -v
go test ./...
go vet ./...
go run ./cmd/opstool -render gdi -keyboardprobe -forcedpi 120
go run ./cmd/opstool -render gdi -theme dark -paintprobe
git diff --name-status --no-renames night-20261123-N10-start...night-20261123-N10-end -- cmd/opstool
git tag --list "night-20261123-N1*-end"
```
