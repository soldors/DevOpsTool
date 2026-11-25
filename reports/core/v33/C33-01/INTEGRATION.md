# C33-01 INTEGRATION · Codex 联审交接

## 变更范围

- `internal/core/browse/browse.go`：目录层范围、会话代次高水位、旧代拒绝、迟到取消终态、`CancelSession`。
- `internal/core/browse/v33_*_test.go`：身份、分页、代次、刷新、健康恢复回归。
- `internal/adapters/postgres/v33_catalog_live_test.go`、`v33_resources_live_test.go`：隔离 PG15/PG16 夹具与资源测量。
- `reports/core/v33/C33-01/`：50 行台账、原始证据、FINAL 与接口说明。
- 未修改 `cmd/opstool`、`internal/core/contracts.go`、依赖或共享路由。

## 消费端影响

- `BrowseResult`、`BrowseRequest`、`Page` 与 `ObjectIdentity` 的 JSON/Go 形状不变。
- 同会话低代次 `Start` 现在返回 `ErrState`；调用方不应在重开后重放旧代次。
- 同会话同目录层的新请求会取消旧请求；同代不同层可并行。旧请求终态固定 canceled 且无载荷。
- 新增 `CancelSession(SessionID)`；共享 UI 当前仍按 BrowseID 取消，行为兼容。Codex 可在关窗/会话收尾时评估改用会话级取消。
- PostgreSQL 目录权限与分页沿用基线，不在本包重复修改生产 SQL。

## 最小复现与复验

- 迟到取消：`checks/C3361-C3364-before.jsonl` 对比 `checks/C3361-C3365-generation.jsonl`。
- 权限投影：`OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -tags live ./internal/adapters/postgres -run '^TestV33C3366Permissions$'`。
- 双版本：`OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -tags live ./internal/adapters/postgres -run '^TestV33C3386CrossVersion$'`。
- 全量回归：`CGO_ENABLED=0 go test -json -count=1 ./...`；vet 与候选命令见 `checks/C3399-index.md` 和 `FINAL.md`。

## 联审关注点

1. 代次高水位以 `SessionID` 为界，目录层范围再以资产和路径为界；请核对共享 UI 是否会复用会话 ID 表达不同资产。
2. `CancelSession` 不删除代次高水位；关闭后重开必须使用更大的代次，旧事件仍会被拒绝。
3. 现有 UI 始终传 generation 0，同层刷新仍由最新 BrowseID 取代；不同层同代并发生效是本包修复点。
4. 真库证据为本机 Windows amd64 回环，目标机与前台验收未完成。

## 收件

- 台账：50/50 PASS，`-RequireCheckpoint` 退出 0。
- 候选：amd64/x86 构建与 GDI 冒烟通过，SHA 见 `FINAL.md`。
- 分支：`v33-core`；end 标签：`v33-C33-01-end`。
- 未推送、合并或部署。
