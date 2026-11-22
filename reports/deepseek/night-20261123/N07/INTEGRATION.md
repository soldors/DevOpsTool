# N07 · INTEGRATION（Shell 和 SQL 键盘、IME 与辅助使用）

## 基线与交付引用

- 起始：`night-20261123-N07-start` = `e5bc355`（= N05-end）
- 结束：`night-20261123-N07-end`（本包最终提交 HEAD）

## 本包改动

| 文件 | 说明 |
| --- | --- |
| `reports/deepseek/night-20261123/N07/PROGRESS.csv`、`FINAL.md`、`INTEGRATION.md` | 30 轮进度与报告 |
| `reports/deepseek/night-20261123/N07/shots/*` | keyboardprobe/paintprobe/smoke 日志、dark、bigresult 截图 |
| `reports/deepseek/night-20261123/N07/checks/night_capture.ps1` | 截图辅助 |

无生产源码改动：键盘焦点/IME 组合（模拟）/模态回焦/对比度均通过既有测试与探针，未复现缺陷。

## 行为与接口变化

- 无接口/动作 ID 变化。焦点链顺序：模块导航→对象树→会话标签→运行与连接→编辑器→结果，沿用 ui-design-spec。

## 已有测试覆盖（复用）

`TestD51FocusAnchor`、`TestD52ImeCompose*`、`TestD53*`（模态焦点陷阱/回焦/变更指纹仅关闭）、`TestD55*`（焦点对比度/选中/图标像素）。

## 待 Codex 裁决与待实机

- D225：全局无障碍（UIA/MSAA）与共享输入路由属公共外壳层，建议 Codex 统一接入。
- D215：真实中文 IME 组合/屏幕阅读器需实机；本包以模拟路径 + 人工复现步骤记录。

## 合并复验

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestD52|TestD53|TestD55|TestD51FocusAnchor'
go run ./cmd/opstool -render gdi -keyboardprobe
go run ./cmd/opstool -render gdi -paintprobe
```
