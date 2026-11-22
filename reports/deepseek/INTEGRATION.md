# DeepSeek · D21–D50 集成说明（INTEGRATION）

本文件列出 UI 侧接口、基线接线、缺少的服务字段、合并前后的能力门禁与复现步骤。
写入范围仅 `cmd/opstool/`、`internal/editor/`、`reports/deepseek/`。

## 1. UI 侧服务边界（我方定义，供 GLM/Codex 接线）

### 1.1 查询执行（沿用基线 core/exec，Demo 用 mockService）

```go
// UI 侧（service_windows.go）
type queryService interface {
    Submit(ctx context.Context, req runRequest, emit func(runEvent)) string // 返回本地 runID
    Cancel(runID string)
}
type runEvent struct { sessionID int; runID string; kind runEventKind; status status; result *resultSnapshot; message string }
```

- 归属：`onRunEvent` 校验 `sessionID`+`runID`，会话关闭/换代丢弃旧事件；全局仅一条运行（`runningSession`）。
- `-live` 用基线 `core/exec.Service`（`live_windows.go`：`queries.Start(ctx, exec.Request{SessionID,Target,SQL})`，事件经 `core.Dispatcher` 回投 `postToUI`）。

### 1.2 API 请求（`api_live_windows.go`）

- 基线依赖：`apicfg.Open/FreezeRequest/Store`、`httpsvc.NewService/Send(ctx,frozen,secrets,limit)/Cancel`、`audit.Service.RecordOnce`。
- UI 边界：
  - 本地发送标识 `apiState.activeSendID`（先分配），后端 `httpsvc` 的 `RequestID` 在 `Send` 执行时才产生；`onLiveAPIResult` 按本地 sendID 归属，旧 sendID 结果丢弃（`TestD30StaleSendIDDropped`）。
  - 取消：`sendLiveAPI` 创建 `context.WithCancel(b.ctx)`，`cancelLiveAPI` 调用对应 cancel；`httpsvc` 以创建时 context 支持 ID 未返回前取消。
  - 发送快照：`snapshotAPIRequest` 冻结 method/url/headers/body/env/auth，不随草稿变化（`TestD29SnapshotStableAgainstDraftChange`）。
- 响应映射：`httpsvc.Response` → `apiResponse`（状态码/头/BodyPreview/BodyBytes/TotalBytes/Truncated/Elapsed/TLS）。非 2xx 为合法响应；网络/超时/取消/TLS 经 `core.Error.Kind` 区分。
- 审计：`recordAPIAudit` → `audit.Record{Module:api, Action:http-request, RefID:send-N, Target:sanitizeAPITarget(...), State, Duration, Counts:bytes}`；`RecordOnce` 去重（`TestD31AuditRecordOnce`）；目标去除 userinfo/查询值。

### 1.3 SSH 会话（`ssh_ops_windows.go`，门禁）

- UI 边界：`sshService` 接口 + `mockSSHService`（Demo）。会话模型 `sshSession{id,hostID,status,lines,input,scroll,gen,sshID,cols,rows,sftp*}`。
- 基线复用（接线槽，激活待门禁）：`adapters/ssh.Client`（`InspectHostKey`/`Ping`/`OpenSFTP`）、`ssh.Manager.Start/Reconnect`、`ssh.Session.Write/Resize/Close`、`sshcfg.Store.Verify/Confirm/Revoke`。
- 主机密钥：UI `hostKeyPrompt` 渲染 `HostKeyInfo{Algorithm,Fingerprint}` + 规范化 host:port；首次确认调用 `sshcfg.Confirm`；变更（`TrustChanged`）只阻断不就地接受。真实握手仍由 `Client` 的 `HostKeyCallback` 校验同一指纹。
- 代次：`sshSession.gen`/`sftpGen` 保证旧连接/旧目录事件丢弃（`TestD43OldGenerationDropped`）。

### 1.4 SFTP 传输

- UI：`startDownload` 先原生「另存为」（`wutil.SaveFileEx`），进度按 `sftpGen` 归属，取消置错误态不显示成功。
- 基线复用（待门禁）：`ssh.SFTPClient.ListDir`、`ssh.TransferManager.Download(ctx,target,secrets,remote,local,onProgress)`/`Cancel(id)`；事件 `EventSFTP` 的 `TransferID` 归属与进度载荷 `TransferProgress{TransferID,RemotePath,Bytes,Total}`。

## 2. 事件语义（沿用 core.Event）

- `ID` = RunID/RequestID/SSHID/TransferID；`SessionID` 仅 SQL；`Generation` 会话/浏览代次；`Seq` 同 ID 单调；终态后无同 ID 事件。
- 消费：UI 主线程 `drainPending()`；`onLiveEvent` 分派 `EventRun/EventConnectTest/EventBrowse/EventHTTPRequest/EventSSH/EventSFTP/EventAudit`。
- 唯一记账：SQL 由 `liveWorkbench.recordRun`（Module=sql），API 由 `recordAPIAudit`，SSH/SFTP 由 `recordSSHAudit`/`recordSFTPAudit`，均 `RecordOnce` 去重。

## 3. 缺少的服务字段 / 兼容差异

| 项 | 现状 | 需要 |
| --- | --- | --- |
| API 分段计时 | `httpsvc.Response` 无 DNS/TCP/TLS 分段 | 若需详情计时，GLM 增加分段；UI 已预留 `phases`（缺失时留空，不崩溃） |
| API 认证真相 | `httpsvc` 支持 bearer/basic/apikey 注入（secrets 键 password/apiKey/username） | 受保护请求需凭据引用解析护栏；UI 已置 `authStyle` 门禁提示 |
| SSH 输出模型 | `Manager` 以 `onOutput([]byte)` 回调原始字节 | UI 现以文本行追加；真实接入需 UTF-8 分片重组与终端尺寸 `Resize(cols,rows)` 接线 |
| SFTP 目录分页 | `ListDir` 一次性返回 | 大目录分页需 GLM 扩展；UI 已按 `sftpGen` 丢弃旧结果 |
| 原生文本字段 IME | 自绘字段用 `WM_CHAR` | 组合输入需 IME context；Scintilla 原生支持，自绘字段待增强 |

## 4. 能力门禁（合并前后）

- 默认 Demo：**零联网**；API/SSH/SFTP 全为模拟状态。
- `-live`：接真实 PostgreSQL（基线）与 API 匿名请求（httpsvc）。**受保护认证、真实 SSH/SFTP 连接保持关闭**，UI 明确提示，须 GLM G23–G26/G28/G30/G32 与 G33–G42 护栏 + Codex 联调后逐项启用。
- 启用顺序（契约）：先服务/适配器，再原生 UI；先 Demo/防闪烁/PostgreSQL，再 API 匿名→受保护认证；再 SSH 信任/终端，再 SFTP 下载；最后 x86/x64 + GDI/D2D 冒烟与实机 DPI/IME/RDP。

## 5. 复现步骤

```powershell
cd D:\Codes\DevOpsTool\.cache\long-run-v2\deepseek-ui
# 全量回归（模拟 + 回环 + 模型）
go test ./cmd/opstool/
# 全局能力探针
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -smoke -render d2d
go run ./cmd/opstool -render gdi -paintprobe      # D22 重绘/GDI 句柄
go run ./cmd/opstool -render gdi -keyboardprobe   # D48 焦点链
# 双架构
$env:GOARCH="386";  go build ./...; go test ./cmd/opstool/ ./internal/core/httpsvc/; $env:GOARCH="amd64"
```

## 6. 建议 Codex 优先审查的风险

| # | 风险 | 来源 | 影响轮次 | 可复现 | 建议 |
| --- | --- | --- | --- | --- | --- |
| R1 | API 受保护认证/秘密变量在真实启用前必须门禁 | httpsvc applyAuth + UI authStyle | D35/D31 | `go test -run TestD31` | 合并前确认凭据护栏与 URL 内嵌凭据检查 |
| R2 | SSH 真实连接/信任接线未启用 | adapters/ssh + sshcfg | D41/D44 | `-module ssh -sshstate prompt` | 先本地夹具启用，核对变更阻断/跨会话隔离 |
| R3 | SFTP 真实下载与临时文件清理接线 | adapters/ssh TransferManager | D46 | 代码 + 抽屉截图 | 启用前核对取消/失败清理与覆盖确认 |
| R4 | 自绘文本字段 IME 组合输入 | interaction onChar WM_CHAR | D25/D48 | 实机 | 实机验证；必要时引入 IMM context |
| R5 | 150% 虚拟化桌面窗口封顶（SM_CXSCREEN 与帧缓冲不一致） | native create 尺寸 | D21/D49 | 启动截图 | 实机按真实 DPI/多屏校准 |
| R6 | 审计写入方唯一性 | recordRun/recordAPIAudit/recordSSHAudit | D36/D47 | `go test -run TestD31Audit` | 合并时确认每类事件唯一记账方与 RefID 去重 |

## 7. 改动文件

- 新增（细节优化）：`cmd/opstool/font_windows.go`（字体枚举/回退/实际字体诊断）、`cmd/opstool/icons_windows.go`（24×24 同源图标 + DPI 缩放）
- 修改（细节优化）：`cmd/opstool/{chrome_windows.go（makeStackFont/makeSpecFont/makeMonoFont 记录实际字体 + getTextFace）,theme_windows.go（fontStackUI 雅黑优先 + fontStackBrand + brand 字体 + targetBarMinH=64）,paint_sql_windows.go（两行目标条、图标委托、导出图标）,paint_shell_windows.go（齿轮/数据库委托、品牌字体）,paint_grid_windows.go（排序箭头独立绘制）,paint_modules_windows.go（详情分栏图标）,native_windows.go（dumpFontResolutions）}`、`internal/editor/editor_windows.go`（浅色行号/注释 #5F6C80）

- 新增：`cmd/opstool/{paint_probe_windows.go,regression_windows_test.go,api_live_windows.go,api_ops_windows.go,api_live_test.go,ssh_ops_windows.go}`
- 重写：`cmd/opstool/{paint_api_windows.go,paint_ssh_windows.go}`
- 修改：`cmd/opstool/{app_windows.go,native_windows.go,chrome_windows.go,interaction_windows.go,ops_windows.go,theme_windows.go,main_windows.go,live_windows.go}`
- 报告：`reports/deepseek/{PROGRESS.md,FINAL.md,INTEGRATION.md,shot.ps1,shot2.ps1,shots/*}`
