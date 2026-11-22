# DeepSeek · D51–D80 接线说明（INTEGRATION）

## 公开签名与实现文件

| 能力 | 桌面实现文件 | 复用的基线服务/签名 | 调用示例 | 归属/取消/终态 |
| --- | --- | --- | --- | --- |
| 认证凭据 | `cmd/opstool/api_auth_windows.go` | `credentials.Store.List/Put/Resolve`（DPAPI）；`authProvider` 窄接口（Demo=mock，live=Store） | `d.openAuthModal()`；`commitAuthDraft()` → `authProv.Put(ref,kind,fields)` | 失败保留旧 credRef+草稿；秘密不入 UI/审计 |
| 受保护 API 发送 | `cmd/opstool/api_live_windows.go` | `apicfg.FreezeRequest/FreezeRequestSecrets`、`httpsvc.Send(ctx,frozen,secrets,limit)` | `sendLiveAPI(sendID,snap)`：后台 `Resolve`→`Freeze`→`Send` | 本地 sendID+viewID 归属；`postToUI` 关窗丢弃；ctx 取消；审计唯一 `recordAPIRequest` |
| 环境迁移 | `cmd/opstool/api_env_windows.go` | `apicfg.PendingLegacySecrets/MigrateLegacySecrets/SecretVariableRefs` | `d.migrateEnvSecrets()` 以 `creds.Put` 适配 | 失败保留 pending 可重试；成功清空 |
| SSH 信任/会话 | `cmd/opstool/ssh_live_windows.go` | `ssh.Client.InspectHostKey/BeginHostKeyConfirmation`、`sshcfg.Store.ConfirmPending/CancelPending`、`ssh.Manager.Start/Reconnect/Session.Write/Resize/Close` | `d.sshLive.inspectAndPrompt(sess,host)` → `confirmPrompt` → `startSession`；`writeInput/resize/disconnect` | 令牌绑定主机+指纹；变更阻断不就地接受；按 sshID+gen 归属输出/关闭 |
| SFTP 浏览 | 同上 / `ssh_live_ui_windows.go` | `ssh.BrowseManager.ListDir/Cancel` | `refreshSFTPDir`→`listDir`；事件经 `route`→`onLiveBrowseDone` | BrowseID+代次归属；loading 非终态；pendingBrowse 防竞态 |
| SFTP 下载 | 同上 | `ssh.TransferManager.Download/Cancel`、`TransferOutcome` | `startDownload`（另存为）→`download`；`onLiveTransferState` | TransferID 归属；running/succeeded/failed/canceled 区分；临时文件+原子改名 |
| 审计 | 复用 `core/audit.Service` | `RecordForHTTP/SSH/SFTP` + `RecordOnce`（按 ID 去重） | 服务层唯一写入 | 秘密/正文/命令/文件内容不入审计 |

## 对照协作契约的入口与门禁

| 契约项 | 入口 | 门禁状态 | 可独立验收方式 |
| --- | --- | --- | --- |
| 模式与桌面 | `runNative` + `-live` | Demo 零联网；真实请求仅 `-live`+用户动作 | `go test ./...`；`-smoke`/`-paintprobe`/`-keyboardprobe` |
| 凭据 | 认证弹窗 + `authProv` | 已接线 credentials.Store（-live）/mock（Demo）；UI 只读元数据、遮蔽录入 | `TestD57/D58` |
| 受保护 API | `sendLiveAPI` | 已开放受保护认证（无凭据零出站）；TLS/重定向/审计在服务层 | `TestD60/61/62`、`TestCodexPreflight*` |
| 环境变量 | `buildEnvVarViews`+`migrateEnvSecrets` | 迁移可重试、遮蔽、缺失标记 | `TestD59` |
| SSH 信任与会话 | `sshLive` | 首次需确认、变更阻断、输出按会话/代次 | `TestD64*`（fxtest 回环） |
| SFTP | `refreshSFTPDir`/`download`/`onLiveTransferState` | 目录/传输独立 ID、取消、原文件保留 | `TestD69`（fxtest 回环） |
| 兼容与实机 | 单次 DPI 换算、双缓冲、Scintilla 字号单位 | GDI 默认 + D2D 自检；Win7 待 SDK 实机 | `-smoke`/`-paintprobe`；D78 双架构 |

## 可独立验收方式

1. `pwsh -File reports/deepseek/v3/accept.ps1` 一次跑通 build/vet/test/冒烟/探针。
2. 回环协议：`go test ./cmd/opstool/ -run 'TestD3|TestD6'`（API）、`-run 'TestD63|TestD64|TestD69'`（SSH/SFTP，使用 `internal/adapters/fxtest` 回环服务器）。
3. PostgreSQL 真实库：复用基线隔离库测试（`internal/adapters/postgres`）。

## 接口差异说明

- `ssh.InspectHostKey` 对 unknown/changed 返回 `ErrHostKey` **同时携带有效 HostKeyInfo**；桌面侧据此区分「需确认/变更」与「真正失败」，不把 ErrHostKey 当连接失败。
- `ssh.BrowseManager` 终态成功 state 为 `"ready"`（非 `"succeeded"`），payload 为 `*ssh.DirListing`；`TransferManager` 成功为 `"succeeded"`、running payload 为 `*TransferProgress`。桌面 `route` 已按类型/状态区分。
- 无新增 GLM 私有字段；`apiVar.credRef` 为桌面侧视图字段（对应 `apicfg.Variable.CredentialRef`）。

## 数据迁移与故障恢复

- 凭据：DPAPI 加密存 `credentials.json`；失败可重试、保留旧引用。
- API 配置：v1 明文秘密隔离待迁移（`PendingLegacySecrets`），迁移失败不清空。
- SSH 主机：`ssh_hosts.json` 原子写，不含秘密。
- 信任：`ssh_trust.json` 原子写，变更指纹阻断且不就地接受。

## 需 Codex 裁决的问题与最小建议

1. **认证弹窗遮罩层级**（影响 D57/D73）：API 模块无 Scintilla 子窗，内联遮罩足够；若后续 API 内嵌 Scintilla，需确认遮罩覆盖。建议联调时核对。
2. **SSH 主机持久化归属**（影响 D63）：当前桌面侧 `ssh_hosts.json`；建议并入 GLM assets/资产存储，统一所有权。
3. **受保护 API 生产可用性**（影响 D60/D62）：本线已接通认证发送与零出站门禁，实际生产开放按合并验收确认。
4. **Win7 包构建**（影响 D78/D79）：需 Codex 用 `scripts/build.ps1 -Win7`+SDK 产出并实机验证。

## 最终 SHA 与交付

- 报告绝对路径：
  - `D:\Codes\DevOpsTool\.cache\long-run-v3\deepseek-ui\reports\deepseek\v3\FINAL.md`
  - `D:\Codes\DevOpsTool\.cache\long-run-v3\deepseek-ui\reports\deepseek\v3\INTEGRATION.md`
  - `D:\Codes\DevOpsTool\.cache\long-run-v3\deepseek-ui\reports\deepseek\v3\PROGRESS.md`
- 30 轮状态摘要：D51–D78 已通过（部分含「模拟/回环」限定）；D79 部分完成（实机待验）；D80 交付报告。详见 FINAL。
- 待实机项：Win7 SP1、Win10、100%/125% 真实 DPI、RDP/跨屏、真实 IME、真实 SSH/SFTP 主机、屏幕阅读器播报。
- 最终 SHA：`04d677bedd9e2f1e27139d67a9502a8567cbf92a`（D80 提交；后续 FINAL SHA 行更新提交随之递增）。开发与产物留本地，发送与发布由用户处理。
