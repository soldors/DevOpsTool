# D31-01 · INTEGRATION

## 与主线/其他线路接口
- **公共窗口过程 / 输入分发 / 全局状态**：归 Codex。本线仅提供布局/命中模型（`layout.go computeLayout`、`chrome.go hitTestClient/topBarControls/topBarModules`）与外壳绘制；未改共享窗口过程。
- **Core**：无跨线依赖（本包纯 UI 外壳）。
- **GLM**：无交互。

## 跨线最小复现/建议
- `pickAvailable` 空栈越界（本线已修 `font_windows.go`）：复现 `pickAvailable(nil)` 在 installed 非空时 panic；建议所有字体栈调用方保证非空或依赖本修复。
- 目标机/前台缺项不影响主线合并；候选与实机验收走用户手工流程。

## 产物与交接
- 代码/证据留本地分支 `v31-deepseek`；本包 end 标记 `v31-D31-01-end`。
- 候选构建（供 D31-05 汇总）：x64/x86/Win7 见后续包；本包仅双架构 `go build` 通过。
- 下一包 D31-02 从本包 end 继续。
