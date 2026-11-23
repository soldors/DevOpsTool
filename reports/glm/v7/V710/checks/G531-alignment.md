# G531 · v7 五包对齐（行动/接线/终态）

| 包 | 界面/行为变更 | 共享接线 | 终态验证 |
| --- | --- | --- | --- |
| V702 | API 显式保存工作稿（draftsByID 按请求 ID） | draftsByID 字段 diff 审阅 | TestV702* 11 项 |
| V704 | 零产品改动（回归主导） | ssh-sess-close Enter 白名单（可选）、关窗聚合 sshShutdownAll | TestV704* 9 项 + 适配器套件 |
| V706 | 追踪/审计筛选指纹归零、R06 预览助手 | trace-row/trace-detail-close/翻页 dispatch、Esc、histrow addFocus | TestV706*/V606* 19 项 |
| V708 | 零产品改动（验证主导） | conn-save demo 分支调 connDialogValidate + NewID | TestV708* 7 项 |
| V710 | sshShutdownAll 并发收尾（窗口关闭处理器建议） | WM_CLOSE 调用入口 | TestV710* 5 项 |

# G545 · 终态 action ID 与 UI 消息对照（压力样本）

| action | UI 反馈 | 终态 |
| --- | --- | --- |
| api-send/api-cancel | 发送/取消按钮切换、响应徽标（成功/超时/已取消/失败） | pending=false + response |
| ssh-toggle/ssh-reconnect | 状态徽标（已连接/连接中/已断开/连接失败/等待确认） | sess.status |
| sftp-download/sftp-cancel | 进度条/取消中/已取消/失败文案/成功 100% | sftpTransfer |
| asset-open/asset-detail | 模块切换/详情面板 | module/inspector or detailsOpen |
| trace-row/audit detail | 追踪详情面板/审计详情面板 | trace.detailOpen/audit.detailOpen |
