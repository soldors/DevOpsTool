# OpsTool 隔离环境冒烟测试清单

本清单只描述**显式 opt-in** 的真实依赖用例。默认离线 `go test ./...` 不读取网络、不启动数据库、不会产生残留。
所有 `*_LIVE` 变量都必须显式设为 `1`；只设 URL/HOST 不会启用任何真实依赖用例。

> 约定：只使用一次性测试账号、一次性数据库/目录；不要再生产环境设置这些变量。
> 下面所有命令在仓库根 PowerShell 执行，并建议显式 `$env:CGO_ENABLED='0'`。

## 0. 默认离线基线（必须全绿，无需任何环境变量）

```powershell
$env:CGO_ENABLED = '0'
go test -count=1 ./internal/...
go test -count=1 ./cmd/opstool
go test -v -count=1 -run '^TestUISpecGate$' ./cmd/opstool
```

真实依赖用例的 opt-in 入口名均含 `TestLive` / `TestSmoke`，默认输出 `--- SKIP`；不带环境的全量执行不得出现连接尝试。

---

## 1. 数据库：权限降级与只读查询

四家账号都用**只读身份**（目标 `ReadOnly=true`）。每个 smoke 都应断言：
`Ping` 的 `Permission==PermissionReadOnly`；只读 `SELECT` 能执行；`UPDATE/DELETE/DDL` 被 `core.ErrPermission` 拒绝或由数据库端拒绝；
目录/补全在权限不足时可降级，不得 panic/泄漏连接。

统一入口 `internal/smoke/db_smoke_test.go` 的 `TestSmokeDBReadOnlyPermissionMatrix`：按已设置的
`OPSTOOL_{MSSQL,ORACLE,MYSQL,PG}_LIVE=1` 分组运行对应子测试，统一断言 Ping 成功、只读 SELECT 的
`snapshot.Permission==PermissionReadOnly`、写语句得到 `core.ErrPermission`；未配置的厂商子测试单独 SKIP。

```powershell
go test -v -count=1 -run '^TestSmokeDBReadOnlyPermissionMatrix$' ./internal/smoke
```

### MSSQL

| 用例 | 环境变量 | 说明 |
|---|---|---|
| `TestLiveMSSQLReadOnlyQuery` | `OPSTOOL_MSSQL_LIVE=1` `OPSTOOL_MSSQL_HOST` `OPSTOOL_MSSQL_PORT` `OPSTOOL_MSSQL_DB` `OPSTOOL_MSSQL_USER` `OPSTOOL_MSSQL_PASSWORD` | 只读 `SELECT 1/N'中文'`；`CREATE TABLE` 期望 `ErrPermission` |
| `TestLiveMSSQLCancelAfterFirstRowThenRetry` / `TestLiveMSSQLExplainThenSelect` | 同上 | 取消首行后重试；EXPLAIN 后普通 SELECT 与资源归零 |
| `TestLiveLocalDBReadOnlyBoundariesAndCredentialRotation` | 再加 `OPSTOOL_MSSQL_ALLOW_FIXTURE=1`（Windows，本机 `sqllocaldb`+`sqlcmd`） | 临时 LocalDB 上的权限边界/凭据轮换；夹具自带建库建登录与 drop 校验 |

```powershell
$env:OPSTOOL_MSSQL_LIVE='1'
go test -v -count=1 -run '^(TestLiveMSSQLReadOnlyQuery|TestLiveMSSQLCancelAfterFirstRowThenRetry|TestLiveMSSQLExplainThenSelect)$' ./internal/adapters/mssql
# 临时 LocalDB 隔离夹具：
$env:OPSTOOL_MSSQL_ALLOW_FIXTURE='1'
go test -v -count=1 -run '^TestLiveLocalDB(ReadOnlyBoundariesAndCredentialRotation|CompletionIdentityAndPermissions)$' ./internal/adapters/mssql
```

### Oracle

| 用例 | 环境变量 | 说明 |
|---|---|---|
| `TestLiveOracleReadOnlyAndCatalog` | `OPSTOOL_ORACLE_LIVE=1` `OPSTOOL_ORACLE_HOST` `OPSTOOL_ORACLE_PORT`(默认1521) `OPSTOOL_ORACLE_USER` `OPSTOOL_ORACLE_PASSWORD` `OPSTOOL_ORACLE_SERVICE`（或 `OPSTOOL_ORACLE_SID`+`OPSTOOL_ORACLE_MODE=sid`，可 `OPSTOOL_ORACLE_SCHEMA`） | 只读 SELECT（V$VERSION 无权限则退化到 USER）、写拒绝、目录分页 |
| `TestLiveOracleCancelAndTimeout` / `TestLiveOracleSafeUpdateGates` | 同上；SafeUpdate 需另设 `OPSTOOL_ORACLE_WRITE_USER`/`OPSTOOL_ORACLE_WRITE_PASSWORD`（可写一次性账号） | 取消/超时；安全更新门禁 |

```powershell
$env:OPSTOOL_ORACLE_LIVE='1'
go test -v -count=1 -run '^(TestLiveOracleReadOnlyAndCatalog|TestLiveOracleCancelAndTimeout)$' ./internal/adapters/oracle
```

### MySQL

| 用例 | 环境变量 | 说明 |
|---|---|---|
| `TestLiveMySQLReadOnlyAndCatalog` | `OPSTOOL_MYSQL_LIVE=1` `OPSTOOL_MYSQL_HOST` `OPSTOOL_MYSQL_PORT`(3306) `OPSTOOL_MYSQL_USER` `OPSTOOL_MYSQL_PASSWORD` `OPSTOOL_MYSQL_DB` | 只读账号 `UPDATE mysql.user` 期望 `ErrPermission`；`SELECT VERSION()`；目录分页 |
| `TestLiveMySQLCancelAndTimeout` / `TestLiveMySQLSafeUpdateGates` | 同上；SafeUpdate 用 `OPSTOOL_MYSQL_WRITE_USER`/`OPSTOOL_MYSQL_WRITE_PASSWORD` | 取消/超时；安全更新门禁 |

```powershell
$env:OPSTOOL_MYSQL_LIVE='1'
go test -v -count=1 -run '^(TestLiveMySQLReadOnlyAndCatalog|TestLiveMySQLCancelAndTimeout)$' ./internal/adapters/mysql
```

### PostgreSQL

| 用例 | 环境变量 | 说明 |
|---|---|---|
| `TestLivePing` / `TestLiveReadOnlySelect` / `TestLiveWriteDenied` / `TestLiveCatalogBrowse` | `OPSTOOL_PG_LIVE=1` `OPSTOOL_PG_HOST` `OPSTOOL_PG_PORT`(5432) `OPSTOOL_PG_DB` `OPSTOOL_PG_USER` `OPSTOOL_PG_PASS` | `Ping.Permission==ReadOnly`；只读 SELECT；写被拒；目录树 |
| `TestLiveLoopbackReadOnlySelect` / `TestLiveLoopbackWriteDenied` / `TestLiveLoopbackMetadata` | 同上（回环只读角色夹具） | 回环权限降级、DDL 拒绝、元数据读取 |

```powershell
$env:OPSTOOL_PG_LIVE='1'
go test -v -count=1 -run '^(TestLivePing|TestLiveReadOnlySelect|TestLiveWriteDenied|TestLiveCatalogBrowse)$' ./internal/adapters/postgres
```

**数据库清理步骤（必须）**

- 测试结束前在 `defer` 里 `Close()/CloseAll()` 释放连接池；确认没有残留会话（Oracle `v$session`、MySQL `SHOW PROCESSLIST`、PG `pg_stat_activity`、MSSQL `sys.dm_exec_sessions`）。
- 只读用例不得提交 DDL/DML。若 SafeUpdate/权限测试用了写账号：只允许操作带 `opstool_smoke_<pid>_<时间>` 前缀的表；在 `t.Cleanup` 或 finally 里 `DROP TABLE IF EXISTS ...`；删除本次临时测试账号/登录（MSSQL 查询 `sys.server_principals`、Oracle/MySQL/PG 查询 `mysql.user`/`pg_roles`/`dba_users` 确认无残留）。
- 终止遗留会话：Oracle `ALTER SYSTEM KILL SESSION '<sid>,<serial#>' IMMEDIATE`；MySQL `KILL <id>`；PG `SELECT pg_terminate_backend(pid)`；MSSQL `KILL <spid>`（只对本次 smoke 的 session id 操作）。
- MSSQL LocalDB 夹具：`sqllocaldb delete` 自动在 `t.Cleanup` 做并检查 `sqllocaldb info`；若中断后仍存在：`sqllocaldb stop opstool_<...> && sqllocaldb delete opstool_<...>`。`sqlcmd` 临时库/登录同理由夹具 drop。
- 本地凭据文件只在 tempdir，`t.TempDir` 结束即删。

---

## 2. SSH 跳板 / 保活 / Legacy

新增可跳过用例在 `internal/adapters/ssh/smoke_optin_test.go`，默认全部 skip；需 `OPSTOOL_SSH_LIVE=1`：

| 用例 | 额外环境变量 | 覆盖 |
|---|---|---|
| `TestSmokeSSHDirectAndKeepalive` | `OPSTOOL_SSH_HOST` `OPSTOOL_SSH_PORT`(22) `OPSTOOL_SSH_USER` `OPSTOOL_SSH_PASSWORD`；可选 `OPSTOOL_SSH_FINGERPRINT_SHA256` | 直连 + 250ms keepalive 900ms 不报 broken + Write + Clean close；Manager.Count()==0 |
| `TestSmokeSSHJumpHost` | 上面全部 + `OPSTOOL_SSH_JUMP_HOST` `..._PORT` `..._USER` `..._PASSWORD` | `ssh.WithDialOptions{JumpHosts}` 两跳；未知主机键 `HostKeyPromptError` 逐跳确认；`Client.Ping` 成功 |
| `TestSmokeSSHLegacyCrypto` | 上面全部 + `OPSTOOL_SSH_LEGACY_CRYPTO=1` | `DialOptions{LegacyCrypto:true}` 对只开了旧 KEX/cipher 的老服务器握手成功 |

```powershell
$env:OPSTOOL_SSH_LIVE='1'
go test -v -count=1 -run '^TestSmokeSSH' ./internal/adapters/ssh
# 单独示例：
go test -v -count=1 -run '^TestSmokeSSHJumpHost$' ./internal/adapters/ssh
```

**清理步骤**

- 用例 `defer sess.Close()`、`defer m.Close()` 并断言 `Manager.Count()==0`；`sshcfg.Store` 只写 `t.TempDir()`，随测试清理。
- 工具中/中断后如残留：在跳板与目标机用一次性账号执行 `who`；仅结束属于该 smoke 账号的 session（管理员可直接结束该测试账号所有 sshd 子进程，如 `pkill -u opstool_smoke`）；确认没有 `sshd: opstool_smoke`。
- 不要使用生产账号/生产跳板机；把非一次性目标写到 `~/.ssh/config` 外。

---

## 3. SFTP 传输与目录刷新

新增 `TestSmokeSFTPTransferAndDirectoryRefresh`（同文件，默认 skip）；在一台一次性 SSH 账号上设置 `OPSTOOL_SFTP_LIVE=1` + `OPSTOOL_SSH_HOST/PORT/USER/PASSWORD` + `OPSTOOL_SFTP_DIR`（该账号可写的专用目录）。

- 步骤：`Client.OpenSFTP` → `Mkdir($OPSTOOL_SFTP_DIR/opstool-smoke-<pid>-<ns>)` → 本地临时 `payload.txt` → `Upload(Overwrite=true)` → `ListDir` 看到新文件（**目录刷新**）→ `ReadSmallFile` 回读内容一致 → 退出。
- 断言上传字节与写盘内容一致；`ListDir` 的新鲜列表含文件且 size 一致。
- **清理**：`defer sc.Remove(ctx, dir, true)` 删除整个 `opstool-smoke-*` 目录并 `defer sc.Close()`；本地文件在 `t.TempDir` 自动删除。若中途 killed 导致残留：在服务器上 `find <OPSTOOL_SFTP_DIR> -maxdepth 1 -name 'opstool-smoke-*' -print` 确认后 `rm -rf` 这些目录，并 `who` 确认无遗留 sshd。
- 用只读 SFTP 账号时应只跑 `ListDir` 断言，别设置可写目录（用例会 skip 在 `Mkdir` 前不强求）。

---

## 4. HTTP/HTTPS 代理 / GBK 响应 / mTLS

新增可跳过用例在 `internal/core/httpsvc/smoke_optin_test.go`，默认 skip；需 `OPSTOOL_HTTPSVC_LIVE=1`：

### 4.1 HTTP / HTTPS 代理

- `OPSTOOL_HTTPSVC_PROXY_URL`：显式 HTTP 代理地址（如 `http://127.0.0.1:3128`）。
- `OPSTOOL_HTTPSVC_PROXY_HTTP_URL`：经该代理的 HTTP 目标 URL。
- `OPSTOOL_HTTPSVC_PROXY_HTTPS_URL`：经该代理的 HTTPS 目标 URL（CONNECT）。
- 可选 `OPSTOOL_HTTPSVC_PROXY_EXPECT`（正文应含），`OPSTOOL_HTTPSVC_PROXY_INSECURE_TLS=1`（仅一次性自签目标）。
- 断言：`Send` err==nil、状态 <400、若设置 EXPECT 正文包含之；同时须在代理访问日志确认请求确实走了代理（不是直连）。
- 命令：`go test -v -count=1 -run '^TestSmokeHTTPSVCProxy$' ./internal/core/httpsvc`

### 4.2 GBK/GB18030 响应

- `OPSTOOL_HTTPSVC_GBK_URL` 指向返回 `Content-Type: ...charset=GBK/GB2312` 的 HTTP(S) URL；可选 `OPSTOOL_HTTPSVC_GBK_EXPECT` 期望中文串。
- 断言：`resp.BodyCharset=="GB18030"`，`BodyPreview` 解码为可读中文且含 EXPECT（不出现乱码）。
- 命令：`go test -v -count=1 -run '^TestSmokeHTTPSVCGBK$' ./internal/core/httpsvc`

### 4.3 mTLS 客户端证书

- `OPSTOOL_HTTPSVC_MTLS_URL` + `OPSTOOL_HTTPSVC_MTLS_CERT_FILE` + `OPSTOOL_HTTPSVC_MTLS_KEY_FILE`；可选 `OPSTOOL_HTTPSVC_MTLS_CA_FILE`（自签 CA）、`OPSTOOL_HTTPSVC_MTLS_INSECURE_TLS=1`。
- 断言：带客户端证书 `Send` 成功、`TLSUsed==true`；可选人工再把 CA 移除/用无证书 profile 确认握手被拒（不应由默认测试替代）。
- 命令：`go test -v -count=1 -run '^TestSmokeHTTPSVCMTLS$' ./internal/core/httpsvc`

**清理步骤**

- HTTP 客户端 `defer svc.Close()` 在 `fixture(t)` 已注册；代理只留访问日志，不留持久资源。
- 临时 mTLS 证书/CA 用专用一次性文件，测试本身不写文件；使用完删除或放临时目录。确认没有遗留的隧道/代理子进程（`netstat -ano | findstr :3128`）；关闭本地临时代理/带 CONNECT 的 `mitmproxy` 等 smoke 设施。
- 用完取消本节的 `OPSTOOL_HTTPSVC_*` 变量，避免后续测试误触网。

---

## 5. 总执行与收尾

```powershell
$env:CGO_ENABLED='0'
# 未设置任何 *_LIVE：必须全部 SKIP，且离线全量仍绿
go test -count=1 ./internal/...
go test -count=1 ./cmd/opstool

# 只跑所有新增 opt-in smoke 的“默认跳过”自检
go test -v -count=1 -run '^(TestSmokeHTTPSVCProxy|TestSmokeHTTPSVCGBK|TestSmokeHTTPSVCMTLS)$' ./internal/core/httpsvc
go test -v -count=1 -run '^TestSmoke(SSH|SFTP)' ./internal/adapters/ssh
```

跑完真实依赖后：

1. 在每个数据库检查残留会话并 KILL 本次 session；删除所有 `opstool_smoke_*` 表/目录/登录，删除 LocalDB 实例。
2. `who` / 连接表确认没有 smoke 账号的 sshd 或 SFTP 会话；删除 `OPSTOOL_SFTP_DIR/opstool-smoke-*`。
3. 关闭并确认本地代理/测试 TLS 服务进程已退出。
4. 逐项清空 `$env:OPSTOOL_*_LIVE`、`OPSTOOL_SSH_*`、`OPSTOOL_SFTP_*`、`OPSTOOL_HTTPSVC_*`（用新的 PowerShell 窗口最稳妥），再跑默认离线基线确认全绿。

## 6. 默认离线 vs 真实依赖入口速查

| 领域 | 默认离线自动断言（始终运行） | 真实依赖 opt-in |
|---|---|---|
| 四数据库权限/只读 | `internal/adapters/{mssql,oracle,mysql,postgres}` 的 `_test.go` 中非 Live 用例（mock/约束） | 各包 `*_live_test.go` 的 `TestLive*`；环境变量见第 1 节 |
| SSH 跳板/保活/Legacy | `internal/adapters/ssh/*_test.go` 的 fxtest 本地 SSH 服务器（如 `TestSSHReconnect...`、`TestSSHKeepalive...`） | `internal/adapters/ssh/smoke_optin_test.go` 的 `TestSmokeSSH*` |
| SFTP 传输/目录 | fxtest `TestSFTP...` 与 `internal/adapters/ssh/*_test.go` | `TestSmokeSFTPTransferAndDirectoryRefresh` |
| HTTP 代理/GBK/mTLS | `internal/core/httpsvc/charset_test.go`、`tls_proxy_test.go`、`mtls_redirect_binary_test.go`（httptest 本地） | `internal/core/httpsvc/smoke_optin_test.go` 的 `TestSmokeHTTPSVC*` |

默认离线测试永远是第一道门；opt-in 用例只在隔离测试机手工跑，不进入默认 `go test ./...` 的阻塞路径。
