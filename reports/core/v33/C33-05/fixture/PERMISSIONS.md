# 只读联合夹具：权限与脱敏

## 运行边界

- 仅在 Windows 本机使用 PostgreSQL 15.3/16.3 临时数据目录，监听 `127.0.0.1` 随机端口。
- `OPSTOOL_PG_LIVE=1` 才启动回环数据库；未设置时相关用例跳过。
- 默认二进制目录为 `C:/Program Files/PostgreSQL/15/bin` 与 `D:/Codes/DevOpsTool/.cache/night-v30/c44-integration/pg16-binaries/bin`，可用 `OPSTOOL_V33_PG15`、`OPSTOOL_V33_PG16` 覆盖。
- 所有账号、密码和数据库内容均为合成夹具；不得把脚本指向生产数据库。
- 回环连接使用 `sslmode=disable`，不构成外部 TLS 验证；生产 TLS 策略仍由 Core 配置入口负责。

## 角色矩阵

| 角色 | 权限 | 预期观察 |
| --- | --- | --- |
| `postgres` | 临时集群管理员，仅用于建库、建表、授权和终止测试后端 | 不进入查询执行路径 |
| `v33_ro` | `CONNECT`、`mixed` schema `USAGE`、`mixed.visible` 全表 `SELECT`、`mixed.partial.allowed` 列级 `SELECT` | 目录只出现 `partial`/`visible`；`partial` 只出现 `allowed`；`hidden` 投影为空 |
| 不存在的合成角色 | 无 | `Ping` 返回 `ErrAuth` |

每个查询连接还执行 `SET SESSION CHARACTERISTICS AS TRANSACTION READ ONLY`。因此 `CREATE TEMP TABLE`、`INSERT` 等写入返回 `ErrPermission`，且服务器行数不变。

## 脱敏契约

- `core.Secrets` 只用于连接和错误脱敏，不写入事件、结果或证据。
- PostgreSQL `28P01`/`28000` → `ErrAuth`；`42501`/`25006` → `ErrPermission`；`3D000` → `ErrNotFound`；连接失败 → `ErrAddress`。
- 服务器异常文案若包含合成密码，返回消息以 `******` 替换；测试同时断言原始密码不出现。
- 取消与超时保持独立分类；关闭后的服务调用返回 `ErrState`，操作名为 `exec.start`、`export.start` 或 `browse.start`。

## 未验条件

- 未操作前台文件对话框、结果网格或剪贴板；可见反馈与跨线接线由 Codex/UI 线复核。
- 当前无授权 Win7 目标机，C3535 的 TARGET 缺口仍保留。
- 未对真实外部 PostgreSQL、生产 TLS 证书或独立目标机做性能/安全认证。
