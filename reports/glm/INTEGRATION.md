# GLM 接线契约（G21–G50，随轮次更新）

本文档列出本线路的公开 Go API、事件样例与已知差异。G21 为基线快照；G22–G50 的增量在此文件追加并标注轮次。基线祖先 `56c3f56`，隔离分支基线 `bc1ab46`。

## 1. 基线公开签名（G21 快照）

### 资产与凭据
```go
// internal/core/assets
func Open(path string) (*Store, error)          // v1 信封；旧裸数组自动迁移
func (s *Store) Save(r Record) error            // 原子写；重名拒绝；失败回滚
func (s *Store) List() []Record
func (s *Store) FindByName(name string) (Record, bool)
func (s *Store) Delete(id core.AssetID) error
type Record struct { ID core.AssetID; Name string; Environment core.Environment;
    Driver core.Driver; Host string; Port int; Database string;
    CredentialRef core.CredentialRef; ReadOnly bool; TLSMode string;
    ConnectUser string; CreatedAt, UpdatedAt time.Time }
func (r Record) Target() core.Target

// internal/core/credentials
func Open(path string, p Protector) (*Store, error)   // p=nil → DPAPI（Windows）
func (s *Store) Put(ref core.CredentialRef, kind Kind, fields map[string]string) error
func (s *Store) Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error)
func (s *Store) Delete(ref core.CredentialRef) error
func (s *Store) List() []Entry
// Kind: password{"password"} / userpass{"username","password"} / apikey{"apiKey"}
```

### API 配置与发送
```go
// internal/core/apicfg
func Open(path string) (*Store, error)
func (s *Store) SaveCollection(c Collection) error
func (s *Store) SaveEnvironment(e Environment) error
func (s *Store) SaveRequest(r Request) error
func (s *Store) ListRequests(collectionID string) []Request
func FreezeRequest(r Request, env *Environment) (FrozenRequest, error)
// Request: ID/CollectionID/Name/Method/URL/Headers/Body/TimeoutSec/CredentialRef/AuthStyle
// Header:  Key/Value/Secret(bool)
// Variable: Key/Value/Secret(bool)

// internal/core/httpsvc
func NewService(events *core.Dispatcher) *Service
func (s *Service) Send(ctx context.Context, frozen apicfg.FrozenRequest,
    secrets core.Secrets, limit int) (core.RequestID, *Response, error)   // 同步
func (s *Service) Cancel(id string)
func (s *Service) Close()
type Response struct { RequestID string; StatusCode int; StatusText string;
    Headers []apicfg.Header; BodyPreview string; BodyBytes int64; TotalBytes int64;
    Truncated bool; TLSUsed bool; RemoteTLS string; Elapsed time.Duration;
    CompletedAt time.Time }
```

### SSH / SFTP
```go
// internal/core/sshcfg
func Open(path string) (*Store, error)
func (s *Store) Check(host string, port int) (TrustState, Record)   // unknown/confirmed
func (s *Store) Verify(host string, port int, algorithm, fingerprint string) TrustState
func (s *Store) Confirm(host string, port int, algorithm, fingerprint string) error
func (s *Store) Revoke(host string, port int) error

// internal/adapters/ssh
func New(trust *sshcfg.Store) *Client
func (c *Client) InspectHostKey(ctx, host string, port int) (HostKeyInfo, sshcfg.TrustState, error)
func (c *Client) Ping(ctx, t core.Target, s core.Secrets) (core.ServerInfo, error)
func (c *Client) OpenSFTP(ctx, t core.Target, s core.Secrets) (*SFTPClient, error)
func (sc *SFTPClient) ListDir(path string) ([]FileEntry, error)

func NewManager(trust *sshcfg.Store, events *core.Dispatcher) *Manager
func (m *Manager) Start(ctx, t core.Target, s core.Secrets, size WindowSize,
    onOutput func(core.SSHID, []byte), onClose func(core.SSHID, error)) (core.SSHID, *Session, error)
func (m *Manager) Reconnect(ctx, id core.SSHID, ...) (*Session, error)
func (s *Session) Write([]byte) (int, error)
func (s *Session) Resize(cols, rows int) error
func (s *Session) Close() error

func NewTransferManager(trust *sshcfg.Store, events *core.Dispatcher) *TransferManager
func (m *TransferManager) Download(ctx, t core.Target, s core.Secrets,
    remotePath, localPath string, onProgress func(TransferProgress)) (core.TransferID, error)
func (m *TransferManager) Cancel(id core.TransferID)
```

### 执行 / 结果 / 导出 / 审计
```go
// internal/core/exec（全局单任务槽）
func NewService(events *core.Dispatcher, resolver core.CredentialResolver) *Service
func (s *Service) Start(ctx context.Context, req Request) (core.RunID, error)
func (s *Service) Cancel(id core.RunID)
func (s *Service) Run(ctx context.Context, req Request) (*Result, error)   // 同步
// Request: SessionID/Generation/Target/SQL/Preview/Timeout

// internal/core/result
func New(snap *core.ResultSnapshot) *View
func (v *View) Sort(keys []SortKey) error
func (v *View) Filter(filters []Filter) error
func (v *View) Page(offset, limit int) []PageRow
func RowID(i int) string

// internal/core/export
func NewService(events *core.Dispatcher) *Service
func (s *Service) Start(ctx context.Context, req Request) (core.TransferID, error)

// internal/core/audit
func Open(path string) (*Store, error)
func (s *Store) Append(rec Record) error
func (s *Store) Query(f Filter, page QueryPage) ([]Record, int, error)
func NewService(store *Store) *Service
func (s *Service) RecordOnce(rec Record) (bool, error)
func RecordForRun(ev core.Event, target, sqlPreview string, started time.Time) (Record, bool)
func RecordForSFTP(ev core.Event, target string, started time.Time) (Record, bool)
```

## 2. 事件样例（G21）

```json
{"kind":"run","id":"run-…","sessionId":"sess-…","generation":3,"seq":2,
 "at":"2026-01-01T00:00:00Z","state":"succeeded","payload":{…快照…}}
{"kind":"sftp","id":"xfers-…","seq":1,"state":"running",
 "payload":{"transferId":"xfers-…","remotePath":"…","bytes":1048576,"total":8388608}}
{"kind":"ssh","id":"ssh-…","seq":1,"state":"connected"}
```
状态机：run=connecting→running→(cancel-requested)→succeeded/failed/canceled/timed-out；
browse=loading→ready/failed/canceled；export/http=sending|running→succeeded/failed/canceled；
ssh=connecting→connected→closed。终态唯一且幂等（Dispatcher 按 ID 清理序号）。

## 3. 已知差异与 G21 备注

- UI 侧使用自己的窄接口（cmd/opstool/service_windows.go 的 queryService/apiService 等）+ mock；
  后端经小型适配器接线，本次不修改 cmd/。
- `httpsvc.Send` 的 RequestID 在调用执行时才产生；UI 需保留本地标识与后端 ID 的映射（契约已约定）。
- 夹具入口：`internal/adapters/fxtest`（NewSSHServer/OpenTrustStore/ConfirmServer），回环专用。
- 已知限制（按轮次处理）：HTTP 重定向跨目标凭据防护（G26）、事件体积上限（G28）、
  SSH 指纹绑定请求代次（G34）、SFTP 目录代次（G39）。

## 4. G22–G32 增量（API 线路）

### 新字段与函数（全部向后兼容）
```go
// apicfg（G23/G24）
type Variable struct { Key string; Value string; Secret bool; CredentialRef core.CredentialRef }
type FrozenRequest struct { /* …原有字段… */ FrozenAt time.Time }
func FreezeRequestSecrets(r Request, env *Environment, values map[string]string) (FrozenRequest, error)
func SecretVariableRefs(env *Environment) []SecretRef        // {EnvID, Key, CredentialRef}
func ValidateFrozen(f FrozenRequest) *core.Error             // 替换后校验
func (s *Store) Reload() error                               // G22
func (s *Store) PendingLegacySecrets() []LegacySecret        // G23 迁移清单
func (s *Store) MigrateLegacySecrets(storeSecret func(ref core.CredentialRef, key, value string) error) (int, error)

// httpsvc（G25–G29）
// Send 行为变化：接入 ValidateFrozen 与出站凭据策略；
// 多值头使用 Add（同键多次）；重定向策略冻结。
type Response struct { /* …原有… */
    HeadersTruncated bool
    StageDNS, StageConnect, StageTLS, StageFirstByte time.Duration
    StagesCollected uint32 }   // 位标志 Stage{DNS,Connect,TLS,FirstByte}Bit

// audit（G31）
func RecordForHTTP(ev core.Event, requestURL string, started time.Time) (Record, bool)
func SanitizeHTTPURL(raw string) string
```

### 受保护发送示例（G32 门禁链路）
```go
// 1. 凭据（受保护存储）→ 2. 引用保存 → 3. 重启 → 4. 解析冻结 → 5. 发送 → 6. 审计
secrets, _ := creds.Resolve(ctx, "cred-gate-1")           // {"username","password"}
refs := apicfg.SecretVariableRefs(&env)                   // 受保护变量引用
values := map[string]string{}
for _, ref := range refs { s, _ := creds.Resolve(ctx, ref.CredentialRef); values[ref.Key] = s["value"] }
frozen, err := apicfg.FreezeRequestSecrets(req, &env, values)
if err := apicfg.ValidateFrozen(frozen); err != nil { /* 拦截 */ }
id, resp, err := httpSvc.Send(ctx, frozen, secrets, 0)    // secrets 供认证头
// 终态事件 → audit.RecordForHTTP(ev, req.URL, started) → auditSvc.RecordOnce(rec)
```

### 冻结语义（G24/G26）
- 待持久化模板（Request/Environment）≠ 冻结元数据（FrozenRequest）≠ 出站秘密（Send 的 secrets 参数）；发送后改模板不影响已发任务。
- 重定向：携带认证/正文/查询参数 → 不自动跟随（3xx 原样返回）；匿名无查询可跟随但 HTTPS→HTTP 降级阻断；最多 5 跳。
- 凭据仅允许 HTTPS 出站；127.0.0.1/localhost/::1 回环豁免（本地联调）。

### 旧配置如何继续运行（G23 迁移说明）
1. v1 文件含明文受保护变量 → `Open` 成功，值被隔离（读取不回填，`PendingLegacySecrets` 可列出）。
2. UI/服务端执行一次迁移：`MigrateLegacySecrets(func(ref, key, value) error { return creds.Put(ref, credentials.KindPassword, map[string]string{"password": value}) })`。
   失败时文件保持原样可重试；成功后写 v2 信封（变量只带 `CredentialRef`）。
3. 保存时拒绝明文受保护变量（错误信息引导先迁移）。v0（无 version）文件自动迁移到当前版本。

### 门禁覆盖（G32 组合用例，apicfg/gate_test.go）
保存引用 → 重启 → 校验（未知变量拦截）→ 冻结（受保护值经伪凭据解析）→ 发送（回环 http+Bearer）→ 取消 → 审计（脱敏：无密码/授权头/查询参数）→ 旧 v1 配置迁移后继续运行。

## 5. G33–G38 增量（SSH 信任与终端）

```go
// sshcfg（G33/G34）
func NormalizeHost(host string, port int) string     // IPv6 方括号键
type PendingConfirmation struct { Token string; Host string; Port int;
    Algorithm, Fingerprint string; State TrustState; InspectedAt time.Time }
func (s *Store) BeginConfirm(host string, port int, algorithm, fingerprint string) (PendingConfirmation, error)
func (s *Store) CancelPending(token string) error
func (s *Store) ConfirmPending(token string) (Record, error)               // 仅 unknown
func (s *Store) ConfirmPendingAfterReview(token string) (Record, error)    // changed 人工核验
// Record.ReConfirmed = 变更指纹经人工核验确认（审计展示）
type Record struct { /* …原有… */ ReConfirmed bool }

// adapters/ssh（G34/G35/G38）
func (c *Client) BeginHostKeyConfirmation(host string, port int, info HostKeyInfo) (sshcfg.PendingConfirmation, error)
type Session struct { ID core.SSHID; Generation uint64; /* … */ }
// Session.Generation：1 起；Reconnect 递增；事件携带 Generation。

// adapters/ssh（G39）
func NewBrowseManager(trust *sshcfg.Store, events *core.Dispatcher) *BrowseManager
func (m *BrowseManager) ListDir(ctx, t core.Target, s core.Secrets, path string) (core.BrowseID, error)
func (m *BrowseManager) Cancel(id core.BrowseID)
type DirListing struct { BrowseID core.BrowseID; Host string; Port int; Path string;
    Generation uint64; Entries []FileEntry; Total int64; Truncated bool; Elapsed time.Duration }
const maxDirEntries = 5000
```

### SSH 指纹确认流程（G34 门禁）
```
InspectHostKey（unknown）→ BeginHostKeyConfirmation → UI 展示指纹
  ├─ 用户确认    → ConfirmPending(token)          → 记录落盘
  ├─ 用户取消    → CancelPending(token)           → 令牌作废
  └─ 变更指纹    → State=changed → ConfirmPending 被拒（ErrHostKey）
                   → 人工核验后 ConfirmPendingAfterReview(token)（ReConfirmed=true）
```
令牌一次性、绑定探查主机；取消后/被新探查取代/主机切换均无法授权。

### 会话代次语义（G38）
- `Session.Generation` 从 1 开始；`Reconnect` 先同步关闭旧会话（输出泵退出），再以同 ID、代次+1 重建；
- 事件（connecting/connected/closed）携带 Generation；closed 每代恰好一次；
- UI 按代次丢弃旧输出：重连返回后旧会话写入返回 ErrState，旧泵已退出（结构性保证）。

### SFTP 目录浏览语义（G39）
- `BrowseManager.ListDir` 异步（BrowseID + Generation）；同 host+path 的新一代使旧代作废，
  旧代结果不发布（canceled 且无载荷）；单次最多 5000 条（Truncated）；取消关闭专用连接解除阻塞读。

### SSH/SFTP 组合门禁（G42，ssh/gate_test.go）
指纹确认 → 开终端（中文回显）→ 列目录（中文）→ 下载（3MiB 成功）→ 取消（24MiB 中途）→
指纹变更阻断（RotateKey）→ 断开回收（服务端会话归零）。

### 试用步骤（DeepSeek 接线参考）
1. UI 收集 host/port + 凭据引用 → `Client.InspectHostKey`；
2. unknown/changed → `BeginHostKeyConfirmation` + 指纹对话框（确认/取消/人工核验）；
3. 确认后 `Manager.Start` 打开终端；`Session.Write/Resize`；输出按 Generation 归属；
4. `BrowseManager.ListDir` 浏览目录（结果按 Generation 丢弃旧代）；`TransferManager.Download` 下载（进度/取消）；
5. 断开：`Session.Close`（幂等）；退出：`Manager.Close/TransferManager.Close/BrowseManager.Close`。

## 6. G45–G50 回归与依赖盘点

- 回归修复（均在适配器/服务内，无公共文件改动）：
  1. `postgres.RunQuery`：资产声明 ReadOnly 时强制会话只读（此前仅适配器开关生效）——G45；
  2. `postgres` 权限探测补 `rolreadonly`（只读角色 → read-only）——G45；
  3. `export.writeCSV`：行短于列数时输出空字段（此前越界 panic）——G47。
- 依赖：无新增第三方依赖；`go.mod` 与基线一致。许可证见 FINAL.md 依赖表。
- 唯一写入方（合并时核对）：assets.json→core/assets；credentials.json→core/credentials；
  api.json→core/apicfg；trust.json→core/sshcfg；history.jsonl→core/audit。
- 并发检测说明：CGO_ENABLED=0 下 `-race` 不可用；以终态唯一性断言 + 资源计数回落 + 重复运行替代（g44-metrics.md）。

## 7. 裁决请求（G50）

| # | 事项 | 来源轮次 | 建议 |
| --- | --- | --- | --- |
| 1 | HTTP 审计唯一写入方 | G31 | 合并时指定 UI 事件订阅处调用 `audit.RecordForHTTP`+`RecordOnce`（SSH/SFTP 同理：RecordForSSHAsset/RecordForSFTPAsset） |
| 2 | SFTP 断点续传 | G40/G41 | 首期不实现（取消清理重下）；如需扩展本地/远端 offset 协议 |
| 3 | 导出公式防护是否含 `-` 前缀 | G47（沿用 G12 裁决） | 维持现状（负号数字保留数值语义） |
| 4 | apicfg v2 迁移的 UI 调用点 | G23 | Open 后检查 `PendingLegacySecrets()`，引导用户迁移（模板见 secrets_test.go） |
| 5 | SSH changed 指纹的人工核验入口 | G34 | UI 提供"信任管理"页：列出 List()、按 ConfirmPendingAfterReview 处理 changed 待确认项 |
| 6 | THIRD_PARTY_NOTICES 补充 | G49 | 本线路无新增依赖；如需统一补充见 v1 报告依赖表 |

## 8. 最终验证汇总（G49 实测）

```
go test ./...        → 15 包 ok（含 cmd/opstool 桌面包）
go vet ./...         → 干净
x64 / x86 构建       → OK（CGO_ENABLED=0）
go run ./cmd/opstool -smoke -render gdi → PASS（workbench visible, SQL editors highlighted, 3000 UI callbacks）
```
