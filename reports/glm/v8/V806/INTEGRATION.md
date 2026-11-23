# V806 · 集成契约

## 文件
| 文件 | 状态 |
| --- | --- |
| `ui_v8_modules_audit_windows.go` | 新增：auditCopySummary/复制按钮 |
| `ui_followup_audit_windows.go` | 详情头部接入复制按钮（1 行） |
| `ui_v8_modules_trace_audit_windows_test.go` | 新增：8 回归 |

## 接线（Codex）
- dispatch `audit-copy-summary` → `d.auditCopySummary()`。
- 可选：详情打开时 Enter = 复制、Esc = 关闭（沿用 trace-detail 先例）。

## 复验
`go test ./cmd/opstool/ -run "TestV806|TestV808" -v`；接线后：详情→复制摘要→粘贴核对。
