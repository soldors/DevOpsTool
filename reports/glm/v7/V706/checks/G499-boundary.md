# G499 · 交付件敏感字段边界（V706）

| 项 | 边界 | 证据 |
| --- | --- | --- |
| 原始载荷 | 追踪详情为元数据投影，不含语句正文/请求体/头（结构保证，源码级断言 G342/G490） | ui_v6_modules_trace_audit_windows.go |
| 绝对下载路径 | 传输 localPath 仅存内存 transfer 态，不出现在报告/CSV/截图 | 全包 shots 为列表/详情态 |
| 凭据/秘密 | audit detail 上游 core.Scrub；本线无真实凭据，示例均为合成值 | TestFollowup*/TestV606G490 |
| 截图 | 全部 Demo/合成数据 | 各包 shots/batch.ps1 |
