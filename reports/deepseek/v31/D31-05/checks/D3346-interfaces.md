# D3346 · 跨线接口与唯一调用方
| 接口 | 归属 | 本线角色 | 唯一调用方 |
| 公共窗口过程/输入分发/全局状态 | Codex | 只提供布局/命中模型与外壳绘制 | main/native 事件入口 |
| `internal/core/sqltext`(Locate/SplitAll) | Core | 只读调用 | cmd/opstool/ops_windows.go runCurrent |
| `internal/core/export` CSV 写入 | Core | 只读经 export service | ops_windows.go exportCSV |
| 实验 UIA provider(`ui_v11/v20_a11y_*`) | DeepSeek | 拥有与实现 | native provider 注册 |
| 编辑器 `internal/editor` | DeepSeek | 拥有与实现 | cmd/opstool panes |
结论：本线未新增公共调用方；跨线语义仍在原归属，交接仅需 Codex 审核 UI 侧。
