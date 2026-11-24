# night-v30 DeepSeek · ROUND-1

工作树 `D:\Codes\DevOpsTool\.cache\night-v30\deepseek-ui` · 分支 `night-v30-deepseek`。
- 起点 `night-v30-follow-up-base` = `e6ab5bb`（产品基线 `f210da4`）。
- 第一轮结束实际 HEAD：`ce22f56`。

## 第一轮进度（30 项：D1–D15 主 + D31–D45 候补，全部 READY）

| 组 | 项 | 状态 |
| --- | --- | --- |
| 主 D1–D15 | 焦点生命周期/复制归属/长值/横滚/执行目标/三编辑器/查找编辑失效/标题栏/冷启动/DPI/双缓冲/字体图标/宽表分栏/目录刷新/串联 | 全 PASS |
| 候补 D31–D45 | 搜索清空/长资产/页按钮/历史溢出/标签溢出/捕获丢失/标题栏DPI边缘/浅色对比/深色焦点/CJK字节/剪贴板失败/悬停成本/模块切回/截图归属/探针 | D44 PARTIAL，其余 PASS |

## 实际产品修复（本线）
- **D1**：`chrome_windows.go clampFocusIndex` — 重绘后焦点索引夹紧，避免换页/切消息/关闭详情后焦点悬空。
- **D10**：`layout_windows.go computeLayout` — 以宽高从原点布局，修复负坐标显示器负宽/负高退化。

## 待实机 / PARTIAL
- **D44** 独占前台屏幕截图（归属校验逻辑已实证，实拍待专用桌面）。
- D8 实机非客户区输入、D12 逐像素基线（已归档 3 DPI 截图）等为视觉/前台事项。

## 测试与构建
- `go test ./... -count=1` = ok（exit 0）
- `go vet ./...` = 0
- x64 `go build ./...` = 0；x86 `go build ./...` = 0
- 30 项 check-follow-up 全 READY。

## 证据索引
- 各 `reports/deepseek/night-v30/<ID>/checks|shots/`；批次索引 `INDEX-01.md`（D1–D5）。

## 下一任务（第二轮）
- 主 D16–D30、候补 D46–D60。从本 HEAD `ce22f56` 原地继续。
