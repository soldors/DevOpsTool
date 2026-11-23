# G10 · API 环境旧数据的秘密迁移与回滚
## 状态：PASS
## 层级：DISK
apicfg 秘密变量凭据引用保存/重开读回/秘密标记与 CredentialRef 保留——全 PASS（TestNV17G10SecretMigrationRollback）。
秘密值不落明文（SaveEnvironment 拒绝受保护变量明文值），仅存 cred:// 引用；证据无秘密值。
