# C32 · 连接超时后的重试

Status: PASS
Evidence: LOOPBACK|checks/c32-loopback-amd64.log.b64
Evidence: LOCAL|checks/c32-exits.txt

## 验收

新增 `night30_retry_live_test.go`：本地 TCP 端接受连接但不完成 PostgreSQL 握手，150ms deadline 返回 `ErrTimeout`；关闭桩端后以同一适配器立即连接健康隔离 PG16，`SELECT 7` 成功，连接数回到基线。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30C32ConnectionTimeoutRetry$' -count=1 -v
# 0
```

环境：Windows amd64、Go 1.26.1、隔离 PG16、本地临时 TCP 桩与合成凭据。原始日志 GBK/CRLF，以 Base64 保存。
