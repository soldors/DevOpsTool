# C54 · PG 池关闭后重开

Status: PASS
Evidence: LOOPBACK|checks/c54-loopback-amd64.log.b64
Evidence: LOCAL|checks/c54-loopback-exits.txt

## 验收

正常 OpenPool 读取 SELECT 1，释放连接并 Close；以同一适配器重新 OpenPool 读取 SELECT 2 成功，旧池关闭、新池连接可用。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30CatalogLive$/^C54$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1、隔离 PG16.3；原始日志 Base64。
