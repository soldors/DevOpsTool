# C44 · 结果类型跨版本

Status: PARTIAL
Evidence: LOOPBACK|checks/c44-pg16-types.log.b64
Evidence: LOCAL|checks/c44-env.txt
Evidence: LOCAL|checks/c44-followup-env.txt

## 已验证与缺项

保留 C12 的隔离 PG16 类型样本：`int4,numeric,timestamptz,date,text`、NULL、截断和只读权限均通过。当前工作树仅有获授权的本地 PG16.3，没有第二个 PostgreSQL 大版本，无法做跨版本排序/类型对照。

下次需要另一个授权隔离本地版本及相同合成查询；不得连接未授权外部服务。环境记录见 `checks/c44-env.txt`。

2026-11-25 续跑复核：本机 PATH 无 PostgreSQL 服务端，用户缓存仅有 `embedded-postgres-binaries-windows-amd64-16.3.0.txz`（22,797,132 字节），未发现第二授权大版本。未下载新版本、未连接外部服务，详细清点见 `checks/c44-followup-env.txt`，因此继续保持 PARTIAL。
