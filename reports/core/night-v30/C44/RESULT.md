# C44 · 结果类型跨版本

Status: PARTIAL
Evidence: LOOPBACK|checks/c44-pg16-types.log.b64
Evidence: LOCAL|checks/c44-env.txt

## 已验证与缺项

保留 C12 的隔离 PG16 类型样本：`int4,numeric,timestamptz,date,text`、NULL、截断和只读权限均通过。当前工作树仅有获授权的本地 PG16.3，没有第二个 PostgreSQL 大版本，无法做跨版本排序/类型对照。

下次需要另一个授权隔离本地版本及相同合成查询；不得连接未授权外部服务。环境记录见 `checks/c44-env.txt`。
