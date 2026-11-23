# G535 · 回调与审计唯一写入方证据

- 回调归属：API emit 回调（sendID）、SFTP 事件（browseOwner/TransferID）、连接测试（testID）——迟到一律丢弃（各包套件）。
- 审计唯一写入方：live 侧经 `b.record`（audit.Service 去重/单写），D31AuditRecordOnce + internal/core/audit 套件出证；UI 不直接写审计。
- 知情边界：窗口关闭聚合（sshShutdownAll）不写审计——取消非用户动作。
