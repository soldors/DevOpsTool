# G472/G488/G490 · DevTools R06 采纳记录

参考：`internal/modules/sql_query/history.go` @ 8970b93。

## 读过的真实代码
- `historyStatementPreview`：首个非空行、rune 截断加 …、空语句占位。
- `historyTimeLabel`：零值 → —，格式 01-02 15:04:05。
- `queryHistoryScopeFor`/`historyScopeSuffix`：TrimSpace；空作用域交回空串（不留坏观感文案）。

## 采纳方式与落点
1. **限长预览**：新增 `auditDetailPreview`（同语义）——审计详情摘要超长时的限长路径（OpsTool 默认整块展示已脱敏摘要，超长才预览，避免超大绘制）。
2. **时间/缺省语义**：OpsTool 详情行已有等价实现（空 → —、0 ms/0 显示为实际零值），测试 G488 钉住。
3. **范围归属**：OpsTool 不引入 scope 列（本地记录无库/schema 维度）；来源标注「数据来源：本地执行记录」保持。

## 差异
- DevTools statement 预览来自脚本原文；OpsTool 追踪详情按 G328 投影不含语句正文——预览助手供审计摘要使用，语句正文保持在 SQL 会话。
