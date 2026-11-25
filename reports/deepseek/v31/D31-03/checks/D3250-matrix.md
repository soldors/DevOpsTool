# D3250 文件矩阵/状态归属/正常入口复跑清单
| 项 | 状态 | 归属 |
| 筛选/排序/复制/详情 | PASS(INJECT) | 结果区 D3201-D3240 |
| CSV 导出(注入) 快照/BOM/顺序/取消重试 | PASS(INJECT) | 导出 D3225-D3230 |
| 真实原生另存为/系统剪贴板 | PARTIAL | 需专用前台 D3221-24/3218/3244/3246 |
复跑: go test ./cmd/opstool/ -run 'TestV31Export.*|TestV31Run.*|TestV31Sort.*|TestV31Copy.*' -v
