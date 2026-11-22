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
| G24 | 已通过 | `core/apicfg`：FrozenRequest.FrozenAt、ValidateFrozen（替换后 URL/头校验：方案/主机/内嵌凭据/头注入/键 token）、FreezeRequestSecrets 错误不泄漏 | `go test ./internal/core/apicfg/`；`go test ./internal/core/httpsvc/`（frozen_test.go：发送期间改模板不影响已发任务，回环验证） | 0 | 无 |
| G25 | 已通过 | `core/httpsvc`：validateOutboundAuth（方法白名单/认证方式/凭据仅 HTTPS 出站，回环豁免）、多值头（Add）、Send 接入 apicfg.ValidateFrozen | `go test ./internal/core/httpsvc/`（outbound_test.go：GET/POST+正文+多值头、TLS+Bearer、HTTP+凭据拒绝、回环豁免、匿名兼容、控制字符拒绝） | 0 | 真实公网 HTTPS 证书链（可选） |
| G26 | 已通过 | `core/httpsvc`：redirectPolicy（按请求 outboundGuard：凭据/正文/查询参数→显式 3xx；HTTPS 降级→ErrTLS；5 跳上限） | `go test ./internal/core/httpsvc/`（redirect_test.go：双源回环 6 用例） | 0 | 无 |
| G27 | 已通过 | `core/httpsvc`：Close 取消进行中请求并等待退出；终态唯一性 | `go test ./internal/core/httpsvc/`（lifecycle_test.go：慢响应取消先于返回、快速完成后取消无效、Close 回收+拒绝新请求、20 并发混合取消每个 ID 恰一个终态） | 0 | 无 |
| G28 | 已通过 | `core/httpsvc`：UTF-8 安全截断、事件预览 16KiB 限幅、敏感响应头值移除、头 64 条/64KiB 截断标记 HeadersTruncated | `go test ./internal/core/httpsvc/`（preview_test.go：5MiB 大响应/空+分块 -1/UTF-8 边界/二进制/敏感头/头超限/事件限幅/回显秘密） | 0 | 无 |
| G29 | 已通过 | `core/httpsvc`：Response.Stage{DNS,Connect,TLS,FirstByte}+StagesCollected 位标志（httptrace 实测；复用连接/未触发阶段=未采集） | `go test ./internal/core/httpsvc/`（timing_test.go：新连接采集、TLS 阶段、复用连接未采集 Connect、UI 区分未采集与 0） | 0 | 无 |
| G30 | 已通过 | `core/httpsvc`：tls_regression_test.go（默认客户端不跳过证书校验；分类矩阵：合法/非 2xx/超时/取消/证书/不可达；错误无凭据） | `go test ./internal/core/httpsvc/` | 0 | 真实公网证书链（可选） |
| G31 | 已通过 | `core/audit/http.go`：RecordForHTTP（终态过滤）、SanitizeHTTPURL（省略查询与用户信息）、`core/httpsvc` Response.HTTPAuditStats | `go test ./internal/core/audit/`（http_test.go：重复终态单条、摘要无查询参数/授权头、失败+取消可追溯、URL 用例表） | 0 | 合并时选定唯一审计写入方（裁决） |
| G32 | 已通过 | `reports/glm/INTEGRATION.md` §4（新字段/Send 示例/冻结语义/迁移说明）+ `core/apicfg/gate_test.go`（外部测试包组合门禁） | `go test ./internal/core/apicfg/`（保存引用→重启→校验→冻结→发送→取消→脱敏审计→旧配置迁移续跑） | 0 | 无 |
| G33 | 已通过 | `core/sshcfg/trust.go`：NormalizeHost（IPv6 方括号/默认端口/空白修剪）、trust_test.go（键一致/首改区分/旧文件重开/覆盖更新/校验） | `go test ./internal/core/sshcfg/`；`go test ./internal/adapters/ssh/`（回归） | 0 | 无 |
| G34 | 已通过 | `core/sshcfg/pending.go`：PendingConfirmation（Begin/Cancel/PendingByToken/ConfirmPending/ConfirmPendingAfterReview，同主机旧令牌作废、changed 普通确认拒绝）、Record.ReConfirmed、`adapters/ssh` BeginHostKeyConfirmation | `go test ./internal/core/sshcfg/`（pending_test.go：流程/取消后拒绝/老确认失效/主机切换隔离/竞争单赢家/变更阻断+核验/旧文件共存） | 0 | 无 |
| G35 | 已通过 | `adapters/ssh/client.go`：dialContext 分两段（TCP DialContext + 握手守护关闭）、取消优先于握手错误、classifyDial 处理 ctx | `go test ./internal/adapters/ssh/`（dial_test.go：握手期取消立即返回+迟到连接关闭、近同时成功、指纹在认证前阻断） | 0 | 无 |
| G36 | 已通过 | `adapters/ssh/client.go`：认证错误固定文案+组合串脱敏（Scrub secrets）、未确认/变更指纹可区分文案；`core/audit/ssh.go`：RecordForSSH | `go test ./internal/adapters/ssh/`（auth_test.go：场景矩阵+文案无密码/用户名+审计无敏感串）；`go test ./internal/core/audit/` | 0 | 无 |
| G37 | 已通过 | `adapters/ssh/ownership_test.go`：双会话独立回显（中文 UTF-8 字节序重组断言）、消息归属、512KB 吞吐（及时且有界）、连续 Resize | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G38 | 已通过 | `adapters/ssh/session.go`：Session.Generation、Manager 代次表、Reconnect 先关旧泵再建新代次、事件携带 Generation | `go test ./internal/adapters/ssh/`（generation_test.go：代次递增+事件归属、旧代次泵退出且写入拒绝、远端断开单终态+资源回收、取消 Start 有 closed） | 0 | UI 按 Session.Generation 丢弃旧代次输出（接线说明在 INTEGRATION.md） |
| G39 | 已通过 | `adapters/ssh/sftpbrowse.go`：BrowseManager（ListDir/Cancel/Close，BrowseID+Generation，有界 5000 条截断，取消关闭专用连接解除阻塞读，换代丢弃旧结果）、保留 SFTPClient.ListDir | `go test ./internal/adapters/ssh/`（browse_test.go：大目录截断/空目录/中文/失败分类/ctx 取消+Cancel(id)/换代丢弃/代次回显） | 0 | 极快机器上取消窗口未命中时跳过（语义由 Cancel 用例覆盖） |
| G40 | 已通过 | `adapters/ssh/sftp.go`：临时文件落点注释明确（同目录原子提交）、提交前 temp.Sync()；commit_test.go（覆盖已有目标/取消后用户文件可读不变/占用目标失败清理） | `go test ./internal/adapters/ssh/` | 0 | 非场景为 Windows 语义（OPSTOOL_SKIP_OCCUPIED 可跳过） |
| G41 | 已通过 | `fxtest` SSHServer.CloseConns（模拟断线）；transfer_test.go（同名双任务 ID 隔离+归属、1MiB 节流+单调、CloseConns 断线打断等待、重复取消+并发 Close 终态唯一/无残留） | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G42 | 已通过 | `adapters/ssh/gate_test.go`（组合门禁：指纹确认→终端→列目录→下载→取消→变更阻断→断开回收）+ INTEGRATION.md §5（指纹流程/代次语义/浏览语义/试用步骤） | `go test ./internal/adapters/ssh/ -run TestFullJourneyGate` | 0 | 无 |
| G43 | 已通过 | `core/audit`：RecordForSSHAsset/RecordForSFTPAsset（资产+环境关联）；ssh_sftp_test.go（追溯/幂等/敏感内容隔离：密码、命令输入、终端输出、文件内容不入审计） | `go test ./internal/core/audit/` | 0 | 无 |
| G44 | 已通过 | `adapters/ssh/stress_test.go`（会话/传输/浏览三组压测）+ `reports/glm/g44-metrics.md`（测量记录与并发检测说明） | `go test ./internal/adapters/ssh/ -run TestStress -v` | 0；会话 20×2.9ms、传输 8×32MiB 快速取消 171ms、浏览 10×21ms，全部资源回落 | -race 需 CGO，已记录替代手段 |
| G45 | 已通过（含 1 项回归修复） | `adapters/postgres`：RunQuery 对 ReadOnly 目标强制会话只读（回归修复）、权限探测补 rolreadonly、SessionInitSQL 提取；regress_test.go | `go test ./internal/adapters/postgres/`（回归：只读强制/TLS 矩阵/中文标识符/25006+42501 映射/权限推导） | 0 | 真实库实机项沿用 g05-postgres-live.md（-tags live） |
| G46 | 已通过 | `core/exec/regress_test.go`：30 并发快速完成×取消竞争（每 ID 恰一终态）、取消后重试、超时释放槽位、关闭拒绝、审计幂等（audit 包既有用例复核） | `go test ./internal/core/exec/`；`go test ./internal/core/audit/ -run TestAuditCountMatchesExecution` | 0 | 无 |
| G47 | 已通过（含 1 项回归修复） | `core/result/regress_test.go` + `core/export/regress_test.go`；`core/export/export.go` 修复：行短于列数时输出空字段（此前 panic） | `go test ./internal/core/result/`；`go test ./internal/core/export/`（公式矩阵/取消事件驱动+旧内容保护/快照不可变/宽表内存） | 0 | RES-01/RES-02 桌面实测归 UI 线 |
| G48 | 已通过 | `internal/core/regress_persist_test.go`（外部测试包：旧资产/凭据/历史重开、三模块终态不碰撞、坏文件+写失败可恢复、秘密不落盘（真实 DPAPI）、唯一写入方核对：各文件首次写入验证） | `go test ./internal/core/` | 0 | credentials.SetReplaceFileForTest 新增（测试注入，生产无影响） |
| G49 | 已通过 | 全量验证：`go test ./...` 15 包过（含 cmd/opstool 桌面）；`go vet ./...` 干净（修复 2 处 vet：Mutex 拷贝）；x64/x86 构建过；桌面冒烟 PASS；-tags live 协议包过 | `go test ./...`；`go vet ./...`；`CGO_ENABLED=0 GOARCH=amd64/386 go build ./cmd/opstool`；`go run ./cmd/opstool -smoke -render gdi` | 0（全部） | Win7 包与真实库/主机实机项沿前列 |
| G50 | 已通过 | `reports/glm/FINAL.md`（30 轮全表）、INTEGRATION.md §6–§8（回归/依赖/唯一写入方/裁决/最终验证） | `go test ./internal/...` | 0 | 无 |
