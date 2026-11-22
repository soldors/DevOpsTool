# GLM · G51–G80 服务与协议进度

- Agent：GLM（服务与协议）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v3\glm-services`
- 分支：`v3-glm-services`；基线提交：`78f54a3`（含 `038f2af` 任务基线）
- 系统：Windows 11（win32 10.0.26300 x64）；Go 1.26.1；`CGO_ENABLED=0`
- 写入范围：`internal/core/`、`internal/adapters/`、`reports/glm/v3/`

| 轮次 | 状态 | 代码或产物 | 实际命令或操作 | 退出码和证据 | 待验项 |
| --- | --- | --- | --- | --- | --- |
| G51 | 已通过 | `reports/glm/v3/INTEGRATION.md`（G51 契约快照：API/SSH/SFTP/审计公开接口、事件样例、验收基线与阻塞点） | `go test ./...`（16 包 ok）；`go vet ./...`；`go run ./cmd/opstool -smoke -render gdi` | 0；BASELINE-OK；桌面冒烟 PASS | 真库（G75）、目标系统实机沿 REL-01 |
| G52 | 已通过 | `core/credentials`：Entry.FieldNames 元数据、RequiredFields/MatchFields/ValidateRef（有效/丢失/字段不匹配可区分）、选择器与错误无值泄漏 | `go test ./internal/core/credentials/`（refs_test.go 5 用例） | 0 | 无 |
