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
