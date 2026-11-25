# D32-01 · INTEGRATION

## 与主线/其他线路接口
- **共享主题配置** `cmd/opstool/theme_windows.go`：不在 DeepSeek 所有权内。本轮发现深色主题主按钮文字对比度 2.27，
  已给出最小复现与建议 diff，交由 Codex 裁决；本包未改该文件。
- **合并修复 2d550349**（`chrome_windows.go` + `font_windows.go`）：两处修复已在本轮复跑确认（D3354），
  其中 `chrome_windows.go` 的跨帧读取导致 `-paintprobe` 回归，本包在所有权内改写为绘制后定位，语义等价。
- Core / GLM：本包无跨线依赖。

## 跨线最小复现（给 Codex）
1. 深色对比：`go test ./cmd/opstool/ -run TestV32ContrastTokens -v` → `dark primary/accent 2.27`。
2. 重绘回归（修复前）：`dist\v32-x64.exe -render gdi -paintprobe` → `paintCount_delta=1 RESULT=FAIL`；修复后 delta=0。

## 产物与交接
- 代码与证据留本地分支 `v32-deepseek`；end 标记 `v32-D32-01-end`。
- 下一包 D32-02 从本包 end 继续；候选构建留到 D32-05 统一产出四份。
