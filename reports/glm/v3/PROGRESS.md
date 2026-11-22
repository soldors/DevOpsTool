# GLM · G51–G80 服务与协议进度

- Agent：GLM（服务与协议）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v3\glm-services`
- 分支：`v3-glm-services`；基线提交：`78f54a3`（含 `038f2af` 任务基线）
- 系统：Windows 11（win32 10.0.26300 x64）；Go 1.26.1；`CGO_ENABLED=0`
- 写入范围：`internal/core/`、`internal/adapters/`、`reports/glm/v3/`

| 轮次 | 状态 | 代码或产物 | 实际命令或操作 | 退出码和证据 | 待验项 |
| --- | --- | --- | --- | --- | --- |
| G51 | 已通过 | `reports/glm/v3/INTEGRATION.md`（G51 契约快照：API/SSH/SFTP/审计公开接口、事件样例、验收基线与阻塞点） | `go test ./...`（16 包 ok）；`go vet ./...`；`go run ./cmd/opstool -smoke -render gdi` | 0；BASELINE-OK；桌面冒烟 PASS | 真库（G75）、目标系统实机沿 REL-01 |
| G52 | 已通过 | `core/credentials`：Entry.FieldNames 元数据、RequiredFields/MatchFields/ValidateRef（有效/丢失/字段不匹配可区分）、选择器与错误无值泄漏 | `go test ./internal/core/credentials/`（refs_test.go 5 用例） | 0 | 无 |
| G53 | 已通过 | `core/apicfg/migrate_test.go`：保护失败（第 N 条）回滚、替换失败保持原件+凭据幂等重试、并发重入恰 3 条、v1/v2/匿名旧配置重开、迁移期间合法配置可用 | `go test ./internal/core/apicfg/` | 0 | 无 |
| G54 | 已通过 | `core/apicfg`：FrozenRequest.SecretSources（path/query/header/body/auth 定位，无值）+ secretValues（内存，不序列化）、RequiredFieldsFor；`core/httpsvc`：outboundSecrets 脱敏集（认证+冻结值）用于预览/头/错误；secret_sources_test.go（回显服务器全泄漏面扫描、无写回验证） | `go test ./internal/core/apicfg/`；`go test ./internal/core/httpsvc/` | 0 | 无 |
| G55 | 已通过 | `core/httpsvc/policy_test.go`：双 TLS 源夹具（A→B）；凭据请求跨源=显式 302 且 B 零命中/授权头不转发；秘密查询=阻断；凭据降级=显式 302、匿名降级=ErrTLS；匿名跟随回归+证书校验保留 | `go test ./internal/core/httpsvc/`（policy_test.go 4 用例） | 0 | 无 |
| G56 | 已通过 | `core/httpsvc`：validateOutboundAuth 出站前字段校验（缺失/空值→invalid，零出站）；`core/credentials`：RequiredFields 接受风格别名 | `go test ./internal/core/httpsvc/`（outbound_decision_test.go：5 拒绝场景零出站、Bearer/Basic/Key 临时凭据、凭据引用字段门禁、匿名兼容） | 0 | 无 |
| G57 | 已通过 | `core/httpsvc/bridge.go`：Bridge.SendProtected（解析→字段校验→提交；签名兼容）；bridge_test.go（结果属性/终态归属/早期取消/缺失引用/字段缺失/重复关闭） | `go test ./internal/core/httpsvc/` | 0 | 桌面接线示例见 INTEGRATION.md §4（随 G62 更新） |
| G58 | 已通过 | `core/httpsvc`：Send 错误路径保留原请求 ID（终态事件同 ID）；preview_g58_test.go（无效 UTF-8 JSON 安全、分块回显秘密脱敏、64KiB 边界、404 与错误可区分） | `go test ./internal/core/httpsvc/` | 0 | 无 |
| G59 | 已通过 | `core/httpsvc/timing_units_test.go`：阶段≤总耗时且非负、TLS 新连接采集、localhost DNS（环境短路径可跳过）、复用连接 Connect 位不置、失败路径无阶段载荷、超时/取消可区分 | `go test ./internal/core/httpsvc/ -run TestStage` | 0 | DNS 触发依环境（IP 字面量用例覆盖未采集语义） |
| G60 | 已通过 | `core/audit`：RecordOnce 双层去重（内存+磁盘扫描，重开不重复记账）、RecordForHTTPPreSend（预发送失败审计，本地标识保留）、http_gate_test.go（敏感路径/长路径截断/切换 UI 保留） | `go test ./internal/core/audit/` | 0 | 无 |
| G61 | 已通过 | `core/httpsvc/races_test.go`：10 并发先取消后响应（重复终态 0）、证书校验期关闭可判定、流阻塞取消+终态唯一、20 并发事件触发取消（终态 20/重复 0，实测报告） | `go test ./internal/core/httpsvc/ -run "TestCancelBeforeResponseLoop|TestCloseDuringCertificate|TestResponseStreamBlocked|TestConcurrentEventTriggered" -v` | 0 | 无 |
| G62 | 已通过 | `core/apicfg/gate_g62_test.go`（v3 门禁：受保护存储→重开→引用校验→TLS 发送→预览裁切→审计唯一→ctx/ID 取消→迁移证据）；httpsvc.SetTransportForTest（门禁注入） | `go test ./internal/core/apicfg/` | 0 | 桌面签名/取消语义随 G80 INTEGRATION 汇总 |
| G63 | 已通过 | `adapters/ssh/compat_test.go`：ResolveTarget（规范化/端口/凭据校验，Target 值冻结）、端口隔离持久化、错误信息无组合串/回显输入 | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G64 | 已通过 | `core/sshcfg/pending.go`：DiscardPending/DiscardHostPending/DiscardAllPendings；lifecycle_test.go（取消/目标切换/窗口结束/重复点击/静默丢弃 vs 取消/changed 三次重入均拒绝） | `go test ./internal/core/sshcfg/` | 0 | 无 |
| G65 | 已通过 | `fxtest` AuthAttempts 计数；`adapters/ssh/phase_test.go`：探查期认证尝试=0、认证失败≥1、变更指纹后不再增加、停滞握手超时 300ms、迟到连接回收 | `go test ./internal/adapters/ssh/ -run "TestPhaseBoundary|TestDialTimeoutStalled|TestLateConnection"` | 0 | 无 |
| G66 | 已通过（含修复） | `adapters/ssh/session.go`：Start 错误路径保留会话 ID（与 Send G58 语义一致）；g66_test.go：阻塞拨号 ctx 取消（ErrCanceled+closed 终态+ID 一致+无残留）、按 (ID,Generation) 状态映射（旧代 closed 不覆盖新代 connected） | `go test ./internal/adapters/ssh/` | 0 | UI 按 INTEGRATION §5 映射 |
| G67 | 已通过 | `adapters/ssh/g67_test.go`：慢消费（50ms/回调）关闭有界≤4s 不永久阻塞、交错进出 A/B/C 无串扰、PTY 建立+连续 Resize、256KB 输入回显字节序完整 | `go test ./internal/adapters/ssh/ -run "TestSlowConsumer|TestInterleavedOpenClose|TestPTYEstablished"` | 0 | 无 |
| G68 | 已通过 | `adapters/ssh/gate_v3_test.go`（资产→确认→认证→输入→重连→变更拒绝→归零）+ INTEGRATION §9（接线样例/令牌生命周期） | `go test ./internal/adapters/ssh/ -run TestSSHJourneyGateV3` | 0 | 无 |
| G69 | 已通过 | `fxtest` SetStallSFTP（握手后阻塞夹具）；`adapters/ssh/sftpbrowse.go`：子系统建立阶段 ctx 可取消；g69_test.go（ctx/ID 取消、Close 有界、旧代事件冻结） | `go test ./internal/adapters/ssh/ -run "TestBrowseCancelDuring|TestBrowseCancelByID|TestBrowseCloseDuring|TestOldBrowseResults"` | 0 | 无 |
| G70 | 已通过 | `adapters/ssh/sftpbrowse.go`：ListDirWithScope（同 host+path 不同 scope 并行不互取消、NUL/超长校验、maxPathLen 4096）；g70_test.go（双会话并行、换代、中文/空/截断区分、长路径、条目不决定本地路径） | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G71 | 已通过 | `core/ssh/sftp.go`：DownloadOptions{Overwrite}+DownloadOpts（未确认→ErrState 保原文件）、SetReplaceFileForTest；g71_test.go（确认/未确认、同目标并发原子提交、磁盘失败保原文件、临时清理） | `go test ./internal/adapters/ssh/` | 0 | 占用文件语义为 Windows（G40 已覆盖） |
| G72 | 已通过（含修复） | `core/ssh/sftp.go`：classifySFTP 补 connection lost→ErrAddress；g72_test.go：拨号/子系统/读取阶段事件边界取消、超时/断开/取消三类终态可区分、取消保原文件 | `go test ./internal/adapters/ssh/ -run "TestCancelAt|TestTimeoutVs|TestCancelKeeps"` | 0 | 落盘阶段为同步原子操作（无取消窗口，见 INTEGRATION） |
| G73 | 已通过 | `core/audit/g73_test.go`：同名双下载独立追踪（succeeded+canceled）、重连代次按 RefID 去重、终端输入/输出/组合凭据/文件内容不入审计（全文扫描） | `go test ./internal/core/audit/` | 0 | 无 |
| G74 | 已通过 | `adapters/ssh/g74_test.go`：双浏览会话并行+三下载并发（2 成功+1 取消）、事件所有者（browse-/xfers- 前缀）、内容校验、资源回落、终态唯一 | `go test ./internal/adapters/ssh/ -run TestSFTPJointMultiSession` | 0 | 桌面轮询接口 = Dispatcher 订阅 + ID 映射（INTEGRATION §10） |
| G75 | 已通过 | `adapters/postgres/loopback_live_test.go`（-tags live；embedded-postgres 回环真库：只读角色、只读事务、INSERT/DDL 拒绝、元数据、系统目录探测作证）；依赖 embedded-postgres v1.28.0（测试专用，交 Codex 核对） | `OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres/ -run TestLiveLoopback -v` | 0；TestLiveLoopbackPing/ReadOnlySelect/WriteDenied/Metadata 全 PASS（Ping 44s 含二进制下载） | Win7 回环库、授权测试库实机沿 REL-01 |
| G76 | 已通过 | `adapters/postgres/g76_test.go`（-tags live 回环真库）：分页 6 页合计 61（servers+60 表）、越界为空、10,000 行宽表截断 1000、取消后重试、CSV 顺序/快照一致性 | `OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres/ -run "TestLiveLoopbackCatalogPaging|TestLiveLoopbackWideAndRetry|TestLiveLoopbackCSVConsistency" -v` | 0（3 PASS） | 无 |
| G77 | 已通过 | `internal/core/regress_audit_test.go`：旧 JSONL 可读+追加、五模块归属（协议任务 ID 各自独立）、终态筛选、SQL 行数/会话归属、重复投递去重 | `go test ./internal/core/` | 0 | 导出与下载使用独立协议任务 ID（契约语义确认） |
| G78 | 已通过 | `internal/core/regress_recovery_test.go`：三存储写失败/坏文件、关窗时 5 并发请求（Close 全取消、终态唯一、资源释放）、关窗后审计重放不重复 | `go test ./internal/core/` | 0 | 无 |
| G79 | 已通过 | 全量复测：`go test ./...` 16 包 ok、`go vet ./...` + `-tags live` 干净、x64/x86 构建 OK、桌面冒烟 PASS、live 全量（含回环真库）ok；依赖清单入 FINAL.md | `go test ./...`；`go vet ./...`；`CGO_ENABLED=0 GOARCH=amd64/386 go build`；`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres/` | 0（全部） | Win7 实机沿 REL-01 |
| G80 | 已通过 | `reports/glm/v3/FINAL.md` + INTEGRATION.md 终稿（30 轮全表、签名、示例、事件与取消语义、迁移、裁决） | `go test ./internal/...` | 0 | 无 |
