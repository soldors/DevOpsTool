# GLM · G21–G50 最终报告

## 环境与摘要

- Agent：GLM（业务服务）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v2\glm-services`
- 分支：`v2-glm-services`；基线 SHA：`bc1ab46`（祖先 `56c3f56`）；**最终源码 SHA：`f103f00`**
- 未提交文件：0（全部已提交本地 git，未推送）
- Go 1.26.1 windows/amd64；Windows 11（win32 10.0.26300 x64）；`CGO_ENABLED=0`
- 最短复跑入口：
  ```powershell
  cd D:\Codes\DevOpsTool\.cache\long-run-v2\glm-services
  go test ./...
  go vet ./...
  $env:CGO_ENABLED='0'; go build ./...
  go run ./cmd/opstool -smoke -render gdi   # 桌面冒烟：PASS
  ```
- 汇总：**30 轮全部已通过**（其中 G45、G47 各含 1 项回归修复）；0 阻塞；待实机项单列。

## 30 轮逐项

| 轮次 | 状态 | 改动或产物 | 实际执行命令或操作 | 退出码和证据路径 | 待验项、环境和影响 |
| --- | --- | --- | --- | --- | --- |
| G21 | 已通过 | `internal/adapters/fxtest/`（共享夹具入口）；INTEGRATION.md 契约清单；ssh 测试迁移到共享夹具 | `go build ./...`；`go test ./...`；`go vet ./internal/adapters/...` | 0 | 无 |
| G22 | 已通过 | `core/apicfg`：版本兼容链（v0 缺 version 迁移）、Reload()、失败保护复核 | `go test ./internal/core/apicfg/`（compat_test.go） | 0 | 无 |
| G23 | 已通过 | `core/apicfg`：Variable.CredentialRef（v2 信封）、明文拒绝、隔离/迁移（MigrateLegacySecrets）、读取不回填 | `go test ./internal/core/apicfg/`（secrets_test.go） | 0；新文件无明文（伪凭据） | UI 侧迁移调用点接入（合并时） |
| G24 | 已通过 | FrozenRequest.FrozenAt、ValidateFrozen（替换后 URL/头/内嵌凭据/头注入）、秘密不泄漏 | `go test ./internal/core/apicfg/`；`go test ./internal/core/httpsvc/`（frozen_test.go） | 0 | 无 |
| G25 | 已通过 | `core/httpsvc`：方法白名单、多值头（Add）、凭据仅 HTTPS 出站（回环豁免） | `go test ./internal/core/httpsvc/`（outbound_test.go） | 0 | 公网证书链（可选） |
| G26 | 已通过 | redirectPolicy：凭据/正文/查询参数→显式 3xx；HTTPS 降级→ErrTLS；5 跳上限 | `go test ./internal/core/httpsvc/`（redirect_test.go 双源夹具） | 0 | 无 |
| G27 | 已通过 | Close 取消进行中请求；终态唯一（并发混合取消） | `go test ./internal/core/httpsvc/`（lifecycle_test.go 4 用例） | 0 | 无 |
| G28 | 已通过 | UTF-8 安全截断、事件预览 16KiB、敏感响应头值移除、头 64/64KiB 截断标记 | `go test ./internal/core/httpsvc/`（preview_test.go 7 用例） | 0 | 无 |
| G29 | 已通过 | Stage{DNS,Connect,TLS,FirstByte}+StagesCollected 位标志（httptrace 实测） | `go test ./internal/core/httpsvc/`（timing_test.go） | 0 | 无 |
| G30 | 已通过 | 分类矩阵（合法/取消/超时/非 2xx/证书/不可达）+ 默认客户端不跳过证书校验 | `go test ./internal/core/httpsvc/`（tls_regression_test.go） | 0 | 真实公网（可选） |
| G31 | 已通过 | `core/audit/http.go`：RecordForHTTP + SanitizeHTTPURL（省略查询/用户信息）、幂等 | `go test ./internal/core/audit/`（http_test.go） | 0 | 唯一审计写入方（裁决） |
| G32 | 已通过 | INTEGRATION.md §4（新字段/示例/冻结语义/迁移说明）+ `apicfg/gate_test.go` 组合门禁 | `go test ./internal/core/apicfg/`（保存→重启→校验→发送→取消→审计→迁移续跑） | 0 | 无 |
| G33 | 已通过 | `core/sshcfg`：NormalizeHost（IPv6 方括号）、trust_test.go（键一致/首改区分/旧文件重开） | `go test ./internal/core/sshcfg/` | 0 | 无 |
| G34 | 已通过 | PendingConfirmation（令牌一次性、绑定探查主机、竞争单赢家、changed 拒绝普通确认+人工核验路径）、Record.ReConfirmed | `go test ./internal/core/sshcfg/`（pending_test.go） | 0 | 无 |
| G35 | 已通过 | dialContext 分两段取消（TCP DialContext + 握手守护关闭）；取消优先；迟到连接关闭 | `go test ./internal/adapters/ssh/`（dial_test.go） | 0 | 无 |
| G36 | 已通过 | 认证错误固定文案+组合串脱敏；未确认/变更指纹可区分文案；`core/audit/ssh.go` RecordForSSH | `go test ./internal/adapters/ssh/`（auth_test.go 矩阵） | 0 | 无 |
| G37 | 已通过 | 双会话归属（中文 UTF-8 字节序重组断言）、512KB 吞吐、连续 Resize | `go test ./internal/adapters/ssh/`（ownership_test.go） | 0 | 无 |
| G38 | 已通过 | Session.Generation、Manager 代次表、Reconnect 先关旧泵；事件携带代次 | `go test ./internal/adapters/ssh/`（generation_test.go） | 0 | UI 按代次丢弃旧输出（INTEGRATION §5） |
| G39 | 已通过 | `adapters/ssh/sftpbrowse.go`：BrowseManager（BrowseID+Generation、有界 5000、取消解除阻塞读、换代丢弃）；保留 ListDir | `go test ./internal/adapters/ssh/`（browse_test.go 5 用例） | 0 | 极快机器跳过取消窗口用例 |
| G40 | 已通过 | 临时文件同目录+Sync 提交；commit_test.go（覆盖/取消保用户文件/占用目标失败清理） | `go test ./internal/adapters/ssh/` | 0 | 占用语义为 Windows（可跳过） |
| G41 | 已通过 | fxtest CloseConns；同名双任务 ID 隔离、1MiB 节流+单调、断线打断、重复取消+并发 Close | `go test ./internal/adapters/ssh/`（transfer_test.go） | 0 | 无 |
| G42 | 已通过 | `adapters/ssh/gate_test.go` 组合门禁（指纹→终端→列目录→下载→取消→变更阻断→断开回收）+ INTEGRATION §5 试用步骤 | `go test ./internal/adapters/ssh/ -run TestFullJourneyGate` | 0 | 无 |
| G43 | 已通过 | `core/audit`：RecordForSSHAsset/RecordForSFTPAsset（资产+环境关联）、敏感内容隔离测试 | `go test ./internal/core/audit/`（ssh_sftp_test.go） | 0 | 无 |
| G44 | 已通过 | stress_test.go（会话 20×、传输 8×32MiB、浏览 10×）+ g44-metrics.md | `go test ./internal/adapters/ssh/ -run TestStress -v` | 0；资源全部回落 | -race 需 CGO（已记录替代手段） |
| G45 | 已通过（含修复） | 回归修复：ReadOnly 目标强制会话只读（RunQuery 补偿路径）；探测补 rolreadonly；SessionInitSQL 提取 | `go test ./internal/adapters/postgres/`（regress_test.go） | 0 | 真实库实机（-tags live，命令沿 g05 文档） |
| G46 | 已通过 | `core/exec/regress_test.go`：30 并发快速完成×取消（终态唯一）、取消后重试、超时释放槽位、关闭拒绝 | `go test ./internal/core/exec/` | 0 | 无 |
| G47 | 已通过（含修复） | 回归修复：writeCSV 行短于列数 panic→空字段；result/export 回归（宽表内存/顺序确定性/公式矩阵/取消事件驱动） | `go test ./internal/core/result/`；`go test ./internal/core/export/` | 0 | 桌面实测归 UI 线 |
| G48 | 已通过 | `internal/core/regress_persist_test.go`：旧存储重开、三模块终态不碰撞、坏文件/写失败可恢复、秘密不落盘（真实 DPAPI）、唯一写入方 | `go test ./internal/core/` | 0 | credentials.SetReplaceFileForTest 新增（测试注入） |
| G49 | 已通过 | 全量验证：test/vet/双架构/桌面冒烟 | `go test ./...`（15 包）；`go vet ./...`（修复 2 处 Mutex 拷贝）；x64/x86 build；`-smoke -render gdi` PASS | 0 | Win7 包与真实库/主机沿前列 |
| G50 | 已通过 | 本报告 + INTEGRATION.md 终稿 + 裁决请求 | `go test ./internal/...`（15 包过）后结项 | 0 | 无 |

**汇总：30 已通过 / 0 部分完成 / 0 阻塞。**

## 协议夹具覆盖（GLM 线）

| 协议 | 夹具 | 覆盖 |
| --- | --- | --- |
| HTTP | httptest（明文+TLS，双源重定向） | 方法/正文/多值头/认证 3 风格/重定向 6 场景/预览与事件限幅/计时分段/分类矩阵 |
| SSH | fxtest.SSHServer（ed25519 主机密钥、密码认证、回显 shell、密钥轮换、CloseConns） | 指纹确认全流程/变更阻断/握手取消/认证矩阵/双会话隔离/代次/断开回收 |
| SFTP | fxtest 内嵌 pkg/sftp Server（真实协议，root=临时目录） | 列目录（大/空/中文/失败）/下载（进度节流/取消清理/断线/占用/覆盖）/压测周期 |
| PostgreSQL | 单测+伪错误注入；真实库用 `-tags live`（环境变量门控） | 只读强制/TLS 矩阵/权限推导/错误码映射/引用/分页 |

## 依赖与许可证（本线路新增/变化）

| 模块 | 版本 | 许可 | 变化 |
| --- | --- | --- | --- |
| github.com/pkg/sftp | v1.13.12 | BSD-3 | 无变化（G19 引入） |
| golang.org/x/crypto | v0.59.0 | BSD-3 | 无变化 |
| github.com/jackc/pgx/v5 及传递依赖 | v5.13.0 | MIT | 无变化 |
| golang.org/x/sys | v0.50.0 | BSD-3 | 基线既有 |
| twgh/xcgui | v1.4.3 | MIT | 基线既有 |

- 无新增第三方依赖（G21–G50 全部基于基线依赖实现）。
- 最低系统：Windows 7 SP1（DPAPI/LoadLibraryEx 基线不变）；x64/x86 均构建通过。
- 兼容变更：apicfg 信封 v1→v2（受保护变量改凭据引用；v0/v1 可重开并迁移）；
  credentials 新增测试注入方法（生产无影响）；其余为加字段/加函数的兼容扩展。

## 待实机清单

1. 真实 PostgreSQL 只读库（`-tags live`，OPSTOOL_PG_* 环境变量）。
2. 真实 SSH/SFTP 主机（大文件、真实 host key 算法、PTY 行为）。
3. Win7 SP1 实机（DPAPI、桌面启动、真实连接）。
4. 公网 HTTPS 真实证书链。
5. Excel/记事本打开 CSV 的实测（RES-02）。

## 复现步骤

见「环境与摘要」最短入口；真实库步骤见 `reports/glm/g05-postgres-live.md`。
