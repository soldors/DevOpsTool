# GLM · G51–G80 最终报告

## 环境与摘要

- Agent：GLM（服务与协议）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v3\glm-services`
- 分支：`v3-glm-services`；基线 SHA：`78f54a3`（含 `038f2af` 任务基线）；**最终 SHA：`3704f96`**
- 工作树状态：干净（全部已提交本地 Git，未推送）
- Go 1.26.1 windows/amd64；Windows 11（win32 10.0.26300 x64）；`CGO_ENABLED=0`；DPI 100%
- 最短复跑入口：
  ```powershell
  cd D:\Codes\DevOpsTool\.cache\long-run-v3\glm-services
  go test ./...
  go vet ./...
  $env:CGO_ENABLED='0'; go build ./...
  go run ./cmd/opstool -smoke -render gdi
  # 回环真库（G75/G76）：OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres/
  ```
- 汇总：**30 轮全部已通过**（G66/G72 含语义修复：Start 错误路径保留会话 ID、connection lost→ErrAddress）；0 阻塞。

## 30 轮逐项

| 轮次 | 状态 | 代码或产物 | 实际命令或操作 | 退出码和证据 | 待验项 |
| --- | --- | --- | --- | --- | --- |
| G51 | 已通过 | `reports/glm/v3/INTEGRATION.md` §1–3（契约快照/事件样例/基线与阻塞点） | `go test ./...`（16 包）；`go vet ./...`；`-smoke -render gdi` | 0；桌面冒烟 PASS | 目标系统实机沿 REL-01 |
| G52 | 已通过 | `core/credentials`：Entry.FieldNames、RequiredFields/MatchFields/ValidateRef | `go test ./internal/core/credentials/`（refs_test.go） | 0 | 无 |
| G53 | 已通过 | `core/apicfg/migrate_test.go`：保护失败回滚、替换失败+幂等重试、并发重入、v1/v2/匿名重开 | `go test ./internal/core/apicfg/` | 0 | 无 |
| G54 | 已通过 | `core/apicfg`：SecretSources（path/query/header/body/auth 定位）+ secretValues（内存）；`core/httpsvc`：outboundSecrets 脱敏集 | `go test ./internal/core/apicfg/`；`go test ./internal/core/httpsvc/`（secret_sources_test.go 回显全泄漏面） | 0 | 无 |
| G55 | 已通过 | `core/httpsvc/policy_test.go`：双 TLS 源 A→B；凭据跨源=显式 302 且授权头不转发；匿名降级=ErrTLS | `go test ./internal/core/httpsvc/` | 0 | 无 |
| G56 | 已通过 | 出站前字段校验（零出站保证）；RequiredFields 风格别名 | `go test ./internal/core/httpsvc/`（outbound_decision_test.go） | 0 | 无 |
| G57 | 已通过 | `core/httpsvc/bridge.go`：Bridge.SendProtected（解析→字段校验→提交）；bridge_test.go | `go test ./internal/core/httpsvc/` | 0 | 无 |
| G58 | 已通过 | Send 错误路径保留请求 ID（终态事件同 ID）；preview_g58_test.go（无效 UTF-8/分块/64KiB 边界/404 区分） | `go test ./internal/core/httpsvc/` | 0 | 无 |
| G59 | 已通过 | timing_units_test.go：阶段≤总耗时非负、TLS 采集、复用 Connect 位不置、失败无阶段载荷 | `go test ./internal/core/httpsvc/ -run TestStage` | 0 | DNS 触发依环境（IP 用例覆盖未采集） |
| G60 | 已通过 | `core/audit`：RecordOnce 双层去重（内存+磁盘）、RecordForHTTPPreSend、http_gate_test.go | `go test ./internal/core/audit/` | 0 | 无 |
| G61 | 已通过 | races_test.go：10 并发先取消后响应（重复 0）、证书校验期关闭、流阻塞取消、20 并发事件触发（终态 20/重复 0 实测） | `go test ./internal/core/httpsvc/ -run "TestCancelBeforeResponseLoop|..."` | 0 | 无 |
| G62 | 已通过 | `core/apicfg/gate_g62_test.go`：受保护存储→重开→校验→TLS 发送→裁切→审计唯一→ctx 取消→迁移证据；httpsvc.SetTransportForTest | `go test ./internal/core/apicfg/` | 0 | 无 |
| G63 | 已通过 | `adapters/ssh/compat_test.go`：ResolveTarget、端口隔离、错误无组合串/回显 | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G64 | 已通过 | `core/sshcfg/pending.go`：DiscardPending/HostPending/AllPendings；lifecycle_test.go（取消/切换/窗口/重复点击/changed 三次重入拒绝） | `go test ./internal/core/sshcfg/` | 0 | 无 |
| G65 | 已通过 | fxtest AuthAttempts 计数；phase_test.go：探查期认证=0、变更指纹后不进入认证、停滞握手 300ms 超时、迟到连接回收 | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G66 | 已通过（含修复） | Start 错误路径保留会话 ID；g66_test.go：阻塞拨号取消（ID 一致+无残留）、按 (ID,Generation) 状态映射 | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G67 | 已通过 | g67_test.go：慢消费关闭有界、交错进出 A/B/C、PTY+连续 Resize、256KB 输入字节序 | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G68 | 已通过 | `adapters/ssh/gate_v3_test.go` 组合门禁 + INTEGRATION §9 接线样例 | `go test ./internal/adapters/ssh/ -run TestSSHJourneyGateV3` | 0 | 无 |
| G69 | 已通过 | fxtest SetStallSFTP（握手后阻塞夹具）；sftpbrowse.go 子系统建立可取消；g69_test.go（ctx/ID 取消、旧代事件冻结） | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G70 | 已通过 | ListDirWithScope（并行 scope 互不取消、NUL/4096 校验）；g70_test.go（双会话并行/换代/中文/空/截断/长路径/条目不决定本地路径） | `go test ./internal/adapters/ssh/` | 0 | 无 |
| G71 | 已通过 | DownloadOptions{Overwrite}+DownloadOpts；g71_test.go（未确认保护/同目标并发原子/磁盘失败保原文件） | `go test ./internal/adapters/ssh/` | 0 | 占用文件语义为 Windows（G40 已覆盖） |
| G72 | 已通过（含修复） | classifySFTP 补 connection lost→ErrAddress；g72_test.go：拨号/子系统/读取阶段事件边界取消、超时/断开/取消可区分、取消保原文件 | `go test ./internal/adapters/ssh/` | 0 | 落盘阶段同步原子（无取消窗口） |
| G73 | 已通过 | `core/audit/g73_test.go`：同名双下载独立追踪、重连代次按 RefID 去重、输入/输出/组合串/文件内容排除 | `go test ./internal/core/audit/` | 0 | 无 |
| G74 | 已通过 | `adapters/ssh/g74_test.go`：双浏览+三下载并发（事件所有者 browse-/xfers- 前缀、终态唯一、资源回落） | `go test ./internal/adapters/ssh/ -run TestSFTPJointMultiSession` | 0 | 无 |
| G75 | 已通过 | `adapters/postgres/loopback_live_test.go`（-tags live 回环真库）：TestLiveLoopbackPing/ReadOnlySelect/WriteDenied/Metadata 全 PASS（只读角色 read-only、25006/42501 拒绝、系统目录探测作证） | `OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres/ -run TestLiveLoopback -v` | 0（4 PASS；Ping 44s 含二进制下载） | Win7 回环库、授权测试库 |
| G76 | 已通过 | `adapters/postgres/g76_test.go`（-tags live）：分页 6 页 61 条、越界空、10,000 行截断 1000、取消后重试、CSV 顺序/快照一致 | `OPSTOOL_PG_LIVE=1 go test -tags live ...` | 0（3 PASS） | 无 |
| G77 | 已通过 | `internal/core/regress_audit_test.go`：旧 JSONL 可读+追加、五模块归属（协议任务 ID 独立）、终态筛选、重复投递去重 | `go test ./internal/core/` | 0 | 无 |
| G78 | 已通过 | `internal/core/regress_recovery_test.go`：三存储写失败/坏文件、关窗 5 并发（Close 全取消+终态唯一+资源释放）、审计重放不重复 | `go test ./internal/core/` | 0 | 无 |
| G79 | 已通过 | 全量复测：`go test ./...` 16 包、`go vet ./...` + `-tags live` 干净、x64/x86 构建、桌面冒烟 PASS、live 全量 ok；依赖清单 | `go test ./...` 等 | 0（全部） | Win7 实机沿 REL-01 |
| G80 | 已通过 | FINAL.md + INTEGRATION.md 终稿（本文件与 §10 之后的裁决） | `go test ./internal/...` | 0 | 无 |

**汇总：30 已通过 / 0 部分完成 / 0 阻塞。**

## 协议覆盖分类

| 类别 | 覆盖 |
| --- | --- |
| 编译 | `go build ./...`（CGO_ENABLED=0）amd64 + 386 全过 |
| 本地自动化 | `go test ./...` 16 包（cmd/opstool 桌面含 layout/paint-buffer 测试） |
| 回环真实协议 | HTTP：httptest 明文+TLS 双源；SSH：fxtest 内嵌 sshd（ed25519、密码认证、回显 shell、密钥轮换、停滞夹具）；SFTP：fxtest 内嵌 pkg/sftp Server；PostgreSQL：embedded-postgres 回环真库（V16，只读角色） |
| 模拟状态 | UI 侧窄接口 mock（cmd/opstool service_windows.go），桌面 Demo 默认零联网 |
| 当前机器原生 UI | `-smoke -render gdi` PASS（工作台可见、SQL 高亮、3000 UI 回调） |
| 目标系统实测 | Win7 SP1 / Win10 / Win11 / RDP / 125%–150% DPI：待实机（REL-01） |
| 真实数据库 | 回环真库全过；用户授权测试库：待接入（同一套 `-tags live` 命令） |

## 依赖与许可证

| 模块 | 版本 | 许可 | 变化 |
| --- | --- | --- | --- |
| github.com/fergusstrange/embedded-postgres | v1.28.0 | MIT | **G75 新增（仅测试）**；传递 lib/pq、xi2/xz、uber-go/goleak（MIT/BSD/Apache） |
| github.com/jackc/pgx/v5 等 | v5.13.0 | MIT | 基线既有 |
| golang.org/x/crypto | v0.59.0 | BSD-3 | 基线既有 |
| github.com/pkg/sftp | v1.13.12 | BSD-3 | 基线既有 |
| golang.org/x/sys | v0.50.0 | BSD-3 | 基线既有 |
| twgh/xcgui | v1.4.3 | MIT | 基线既有 |

最低系统：Windows 7 SP1（DPAPI/LoadLibraryEx 基线不变）；x64/x86 构建过。

## 待实机清单

1. Win7 SP1 / Win10 / Win11 / RDP / 125%–150% DPI 桌面实测（DeepSeek 侧证据 + 后端跟随）。
2. 用户授权测试库：同命令 `-tags live` 换连接环境变量即可。
3. 真实 SSH/SFTP 主机与公网 HTTPS 证书链（回环已覆盖协议语义）。
