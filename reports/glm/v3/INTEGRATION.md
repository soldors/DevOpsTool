# GLM 接线契约（G51–G80，随轮次更新）

基线：分支 `v3-glm-services`，HEAD `78f54a3`（含 `038f2af` 联合回归基线）。本文件 G51 为基线快照；后续轮次增量追加并标注轮次。

## 1. 公开接口快照（G51）

### 凭据（internal/core/credentials）
```go
func Open(path string, p Protector) (*Store, error)   // p=nil → DPAPI（Windows，crypt32）
func (s *Store) Put(ref core.CredentialRef, kind Kind, fields map[string]string) error
func (s *Store) Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error)
func (s *Store) Delete(ref core.CredentialRef) error
func (s *Store) List() []Entry                        // Entry{Ref,Kind,UpdatedAt}，无秘密
func (s *Store) SetReplaceFileForTest(fn func(from, to string) error) // 测试注入（G48）
// Kind: password{"password"} / userpass{"username","password"} / apikey{"apiKey"}
// 错误语义：缺失→ErrNotFound；空引用→ErrInvalid；解密失败→ErrPermission
```

### API 配置与发送
```go
// internal/core/apicfg（信封 v2）
func Open(path string) (*Store, error)
func (s *Store) SaveCollection/SaveEnvironment/SaveRequest(...)
func (s *Store) ValidateRequest(r Request, envID string) error
func (s *Store) PendingLegacySecrets() []LegacySecret
func (s *Store) MigrateLegacySecrets(storeSecret func(ref core.CredentialRef, key, value string) error) (int, error)
func FreezeRequest(r Request, env *Environment) (FrozenRequest, error)          // 拒绝未解析 Secret 变量
func FreezeRequestSecrets(r Request, env *Environment, values map[string]string) (FrozenRequest, error)
func SecretVariableRefs(env *Environment) []SecretRef
func ValidateFrozen(f FrozenRequest) *core.Error
// Variable{Key,Value,Secret,CredentialRef}；FrozenRequest 含 FrozenAt

// internal/core/httpsvc（同步；重定向策略冻结）
func NewService(events *core.Dispatcher) *Service
func (s *Service) Send(ctx, frozen apicfg.FrozenRequest, secrets core.Secrets,
    limit int) (core.RequestID, *Response, error)
func (s *Service) Cancel(id string)
func (s *Service) Close()                                                        // 取消进行中并等待
// Response: StatusCode/Headers(敏感值移除)/BodyPreview/BodyBytes/TotalBytes(-1=未知)/
//           Truncated/HeadersTruncated/TLSUsed/Stage{DNS,Connect,TLS,FirstByte}/StagesCollected
// 策略：凭据仅 HTTPS 出站（127.0.0.1/localhost/::1 回环豁免）；凭据/正文/查询参数→
//       重定向显式 3xx；HTTPS→HTTP 降级阻断；5 跳上限；方法白名单
```

### SSH / SFTP
```go
// internal/core/sshcfg（v1 信封）
func Open(path string) (*Store, error)
func NormalizeHost(host string, port int) string                  // IPv6 方括号
func (s *Store) Check/Verify/Confirm/Revoke/ConfirmPendingAfterReview(...)
type PendingConfirmation struct { Token,Host string; Port int; Algorithm,Fingerprint string;
    State TrustState; InspectedAt time.Time }
func (s *Store) BeginConfirm(host string, port int, algorithm, fingerprint string) (PendingConfirmation, error)
func (s *Store) CancelPending(token string) error
func (s *Store) ConfirmPending(token string) (Record, error)                // 仅 unknown
func (s *Store) ConfirmPendingAfterReview(token string) (Record, error)     // changed 人工核验

// internal/adapters/ssh
func New(trust *sshcfg.Store) *Client
func (c *Client) InspectHostKey(ctx, host, port) (HostKeyInfo, sshcfg.TrustState, error)
func (c *Client) BeginHostKeyConfirmation(host, port, info) (sshcfg.PendingConfirmation, error)
func (c *Client) Ping(ctx, t, s) (core.ServerInfo, error)
func (c *Client) OpenSFTP(ctx, t, s) (*SFTPClient, error)
func (sc *SFTPClient) ListDir(path string) ([]FileEntry, error)             // 同步，保留

func NewManager(trust, events) *Manager                     // Session.Generation 1 起
func (m *Manager) Start/Reconnect/Get/Count/Close(...)
func NewTransferManager(trust, events) *TransferManager     // 临时文件+Sync+原子重命名
func (m *TransferManager) Download(ctx, t, s, remotePath, localPath, onProgress) (core.TransferID, error)
func NewBrowseManager(trust, events) *BrowseManager         // 有界 5000、换代丢弃
func (m *BrowseManager) ListDir(ctx, t, s, path) (core.BrowseID, error)
```

### 执行 / 结果 / 导出 / 审计
```go
// internal/core/exec（全局单任务槽；迁移表状态机）
func NewService(events, resolver) *Service
func (s *Service) Start(ctx, Request) (core.RunID, error)   // Request{SessionID,Generation,Target,SQL,Preview,Timeout}
func (s *Service) Cancel(id core.RunID)
// internal/core/result：New/Sort/Filter/Page/RowID（NULL 恒最小、稳定同值序）
// internal/core/export：Start(ctx, Request)（UTF-8 BOM、RFC4180、公式防护=,+,@,Tab、原子提交）
// internal/core/audit：Open/Append/Query/Get/RecordOnce + RecordForRun/RecordForSSH(Asset)/RecordForSFTP(Asset)/RecordForHTTP
// internal/adapters/postgres：Adapter{ReadOnlySession} + SessionInitSQL(timeoutMillis, readOnly)
```

## 2. 事件样例（G51）

```json
{"kind":"run","id":"run-…","sessionId":"sess-…","generation":3,"seq":2,"state":"succeeded"}
{"kind":"browse","id":"browse-…","generation":2,"state":"ready","payload":{…DirListing…}}
{"kind":"ssh","id":"ssh-…","generation":2,"state":"closed"}
{"kind":"sftp","id":"xfers-…","state":"running","payload":{"bytes":1048576,"total":8388608}}
{"kind":"http-request","id":"req-…","state":"succeeded","payload":{…Response…}}
```
终态唯一（Dispatcher 按 ID 清理序号）；Generation 回显请求代次供 UI 丢弃旧输出。

## 3. G51 验收基线与阻塞点

| 项 | 状态 | 说明 |
| --- | --- | --- |
| 全量测试 | ✅ 16 包 `ok`（含 cmd/opstool 桌面） | `go test ./...` |
| 静态检查 | ✅ `go vet ./...` 干净 | |
| 桌面冒烟 | ✅ `-smoke -render gdi` PASS | GDI 工作台可见、SQL 高亮、3000 次 UI 回调 |
| HTTP/SSH/SFTP 协议 | ✅ 回环真实协议（httptest + fxtest 内嵌 sshd/sftp-server） | fxtest 为共享夹具入口 |
| PostgreSQL 真库 | ⏳ 待 G75 | 本机无 docker/psql；计划采用回环 PostgreSQL（embedded-postgres 本地下载二进制，属依赖变更→交 Codex 最小建议）；不可行则列待实机 |
| Win7/Win10/Win11 实机 | ⏳ 待实机 | 需目标环境，沿 REL-01 清单 |

阻塞点：无代码阻塞；外部环境仅真库与目标系统（G75 处理）。

## 9. G63–G68 增量（SSH 线，v3）

```go
// adapters/ssh（G63/G66/G68）
func (c *Client) ResolveTarget(host string, port int, credRef core.CredentialRef) (core.Target, *core.Error)
func (m *Manager) Start(...) (core.SSHID, *Session, error) // 错误路径也返回 ID（事件同 ID）
type Session struct { ID core.SSHID; Generation uint64; Done() <-chan struct{}; /* … */ }

// core/sshcfg（G64）
func (s *Store) DiscardPending(token string)              // 目标切换（静默）
func (s *Store) DiscardHostPending(host string, port int) // 目标切换
func (s *Store) DiscardAllPendings()                       // 窗口结束
type Record struct { /* … */ ReConfirmed bool }
```

### 桌面接线样例（G68 组合门禁流程，ssh/gate_v3_test.go）
```
ResolveTarget(host, port, credRef)                    // 目标构造与校验
InspectHostKey → unknown → BeginHostKeyConfirmation   // 指纹确认（认证尝试=0）
ConfirmPending(token)                                 // 用户确认
Manager.Start → Session.Write/Resize                  // 正常连接，不自动下发命令
Manager.Reconnect(同 ID) → Generation+1               // 重连
密钥轮换 → InspectHostKey → changed → 连接阻断         // 变更拒绝
Session.Close → 服务端会话/连接归零                    // 回收
```

### 令牌生命周期（G64）
- 取消：CancelPending（痕迹"取消"）；目标切换：DiscardHostPending（静默）；
- 窗口结束：DiscardAllPendings；重复点击：首个 ConfirmPending 消费令牌，后续失败；
- changed 指纹：ConfirmPending 恒拒绝（ErrHostKey），仅 ConfirmPendingAfterReview 可确认（ReConfirmed=true）。
