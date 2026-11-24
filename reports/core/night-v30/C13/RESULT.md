# C13 · 可取消的真库查询

Status: PASS
Evidence: LOOPBACK|checks/c13-loopback-amd64.log.b64
Evidence: LOCAL|checks/c13-exits.txt

## 验收

复用 C12 隔离 PG16 夹具，正常 `RunQuery` 入口执行慢查询：

- `pg_stat_activity` 观测到 `pg_sleep(10)` 开始后显式 cancel，返回 `ErrCanceled`。
- 150ms 父 deadline 执行 `pg_sleep(5)`，返回 `ErrTimeout`。
- 不存在对象返回 `ErrInternal`；紧接 `SELECT 42` 重试成功。
- 每步后轮询连接数回到管理员基线，确认取消/失败连接释放；适配器无事件总线，终态由单次调用错误归属，不虚构 UI 终态。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30Live$/^C13$' -count=1 -v
# 0
```

环境：Windows amd64、Go 1.26.1、隔离 PostgreSQL 16.3、合成只读查询。原始日志为 Base64；未使用外部服务。
