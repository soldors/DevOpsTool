# G10 · API 环境旧数据的秘密迁移与回滚 · RESULT

Status: PASS

Evidence: LOCAL|checks/G10-run.log

## 结论

手写 v1 旧配置（version=1，含受保护明文 token + 公开变量 + 匿名请求）在隔离 TempDir 全周期验证：

- **旧配置摘要**：Open 即隔离明文——PendingLegacySecrets 报 1 条 {e1, token}，常规读取（ListEnvironments）不回填秘密值。
- **失败回滚**：受保护存储写入失败（synthetic store failure）→ 迁移报错、配置文件字节级原样（rawBefore == rawAfter），可重试。
- **重开保留**：失败后重开，待迁移状态仍 1 条。
- **恢复后磁盘状态**：迁移成功（1 条）→ 重开核对：token 仅剩引用元数据（Secret=true、Value=""、CredentialRef=`apivar:e1:token`），磁盘原始字节不含明文（明文移除）；公开变量 base_url 原值不变；匿名请求 r1（GET /orders + X-Tag anon）原样不变。
- **安全引用元数据**：迁移回执 ref/key 逐一核对，一次性合成秘密值仅存在于内存传递（证据日志不记录原文）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G10SecretMigrationRollback' -v` → exit 0（见证据日志）。

## 观察值

- 迁移条数 1，引用格式 `apivar:<env>:<key>`；失败路径零磁盘写入。

## 补测条件

无（迁移层级：v1→v2 文件级迁移，层级为 DISK/LOCAL 当前机隔离目录）。
