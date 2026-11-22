# GLM · G21–G50 服务与协议进度

- Agent：GLM（业务服务）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v2\glm-services`
- 分支：`v2-glm-services`；基线提交：`bc1ab46 Freeze reviewed OpsTool baseline for rounds 21 to 50`（祖先 `56c3f56`）
- 系统：Windows 11（win32 10.0.26300 x64）；Go 1.26.1；`CGO_ENABLED=0`
- 写入范围：`internal/core/`、`internal/adapters/`、`reports/glm/`

| 轮次 | 状态 | 改动或产物 | 实际执行命令或操作 | 退出码和证据 | 待验项 |
| --- | --- | --- | --- | --- | --- |
| G21 | 已通过 | `internal/adapters/fxtest/`（sshserver.go、trust.go，可复用夹具入口）；ssh 包测试改用 fxtest；`reports/glm/INTEGRATION.md` 契约清单（G21 快照） | `go build ./...`；`go test ./...`（15 包全过，含 cmd/opstool 桌面包）；`go vet ./internal/adapters/...` | 0（BASELINE-OK；`ok opstool/internal/adapters/ssh`） | 无 |
| G22 | 已通过 | `core/apicfg/store.go`：版本兼容链（v0 缺失 version 自动迁移）、Reload()、失败保护复核 | `go test ./internal/core/apicfg/`（新增 compat_test.go：旧配置重开/迁移、未知版本拒绝、写失败保持上一版、Reload、并发 8 保存 ID 引用一致、同名并发恰一个成功） | 0 | 无 |
| G23 | 已通过 | `core/apicfg`：Variable 增加 CredentialRef（v2 信封）、SaveEnvironment 明文/引用校验、读取不回填、PendingLegacySecrets/MigrateLegacySecrets、FreezeRequest 拒绝未解析受保护变量、FreezeRequestSecrets | `go test ./internal/core/apicfg/`（secrets_test.go：隔离/迁移/失败保原件/新文件无明文/伪凭据链路/错误不泄漏） | 0 | UI 侧迁移调用点（PENDING 项→credentials.Put）在合并时接入 |
