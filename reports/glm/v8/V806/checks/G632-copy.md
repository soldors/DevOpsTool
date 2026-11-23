# G632 · 复制摘要接线（Codex）
- action `audit-copy-summary` 已由 paintAuditDetail 登记焦点；
- dispatch 加 `case "audit-copy-summary": d.auditCopySummary()`（本线处理器已实现）；
- Enter/Esc：详情打开时 Enter 优先复制/关闭按现有关闭按钮语义，Esc 关闭详情。
