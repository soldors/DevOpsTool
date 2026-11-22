# N05 · INTEGRATION（原生窗口、DPI 与重绘兼容）

## 基线与交付引用

- 起始：`night-20261123-N05-start` = `06bd17c`（= N03-end）
- 结束：`night-20261123-N05-end`（本包最终提交 HEAD）

## 本包改动（`git diff --name-status --no-renames <start>...HEAD`）

| 文件 | 说明 |
| --- | --- |
| `reports/deepseek/night-20261123/N05/PROGRESS.csv` | 30 轮进度 |
| `reports/deepseek/night-20261123/N05/FINAL.md`、`INTEGRATION.md` | 报告 |
| `reports/deepseek/night-20261123/N05/shots/*` | DPI/dark/compact 截图 + fonts/paintprobe/keyboardprobe/d2d 日志 |
| `reports/deepseek/night-20261123/N05/checks/night_capture.ps1` | 截图辅助（沿用 N03） |

无生产源码改动：窗口/DPI/重绘在本机验证通过，未复现缺陷。

## 行为与接口变化

- 无。窗口手势（拖动/双击最大化/最小化/居中）、DPI 单次换算、图标/字体缓存释放均沿用基线；`toolbarHeight=48`/`sqlToolStripHeight=32` 隔离不变。

## 构建与兼容

- x64/x86 本机构建 0，哈希记录于 FINAL。
- Win7 候选（build.ps1 -Win7 + 实机）待构建/实机（PARTIAL D194/D195），复现步骤见 FINAL。

## 待 Codex 关注

- Win7 候选需在相应 SDK 环境构建并在 Win7 SP1 镜像实机冒烟。
- 两线合并后需重跑六模块 × 两主题 × 紧凑 × x64/x86 与 GDI/D2D 冒烟。

## 合并复验

```powershell
go build ./...; go vet ./...; go test ./...
$env:GOARCH='amd64'; go build -o dist/x64.exe ./cmd/opstool; $env:GOARCH='386'; go build -o dist/x86.exe ./cmd/opstool; $env:GOARCH='amd64'
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
```
