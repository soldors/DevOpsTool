# C3110 可复跑目录夹具

## 二进制与门控

- PG15.3 默认读取 `C:\Program Files\PostgreSQL\15\bin`，可用 `OPSTOOL_V31_PG15` 覆盖。
- PG16.3 默认读取 `D:\Codes\DevOpsTool\.cache\night-v30\c44-integration\pg16-binaries\bin`，可用 `OPSTOOL_V31_PG16` 覆盖。
- 仅在 `-tags live` 且 `OPSTOOL_PG_LIVE=1` 时启动；缺少二进制会明确跳过，不访问系统服务。
- 每个版本使用 `os.MkdirTemp` 的独立根目录、`initdb` 临时数据目录、`127.0.0.1` 临时端口；结束由 `pg_ctl stop -m fast` 停库后删除根目录。

## 复跑命令

```text
OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -timeout 5m -tags live ./internal/adapters/postgres -run '^TestV31C31Catalog$/^C31(06|07|08|09|10)$'
```

## 种子与清理

- 种子定义：`internal/adapters/postgres/v31_catalog_live_test.go` 的 `v31SeedStatements`。
- 本轮拼接脚本 SHA256：`3e09fd6bc5421d59bd985e5396ed0b1f6d36281b554e2098c657d99d78df5f88`。
- `TestV31C31Catalog/C3110` 实测两个临时根目录在停库后均不存在；原始事件见 `checks/C3106-C3110.jsonl`。
