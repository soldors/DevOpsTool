# C3339 · 五包重复夹具与可维护入口

## 本包新增入口

| 入口 | 覆盖 | 复用夹具 |
| --- | --- | --- |
| `internal/adapters/postgres/v31_permissions_live_test.go:19` `TestV31C31PermissionsLive` | C3301–C3308、C3310 | `newV31CatalogFixture` |
| `internal/adapters/postgres/v31_runtime_live_test.go:14` `TestV31C31RuntimeLive` | C3311、C3312、C3317、C3318 | 同一双版本夹具、`v31ExecRequest`、`v31WaitTerminal` |
| `internal/adapters/postgres/v31_e2e_live_test.go:20` `TestV31C31E2ELive` | C3321–C3325、C3327 | 同一双版本夹具、`v31SeedExportWide`、`v31ReadExportCSV` |
| `internal/core/exec/v31_lifecycle_test.go:13` `TestV31C31Lifecycle` | C3313–C3316、C3319、C3320 | 既有 `lifecycleFixture`、`lifecycleRunner`、`waitTerminalFor` |
| `internal/core/export/v31_endtoend_test.go:19` `TestV31C31EndToEnd` | C3326、C3329、C3330 | 既有 `c9NewService`、`c2InstallHooks`、`c5WriteOldTarget` |

## 共享 Helper

- `internal/adapters/postgres/v31_catalog_live_test.go:96` `newV31CatalogFixture`：PG15.3/PG16.3 临时集群、回环端口、清理和停止。
- `internal/adapters/postgres/v31_permissions_live_test.go:204` `v31ExecRequest`：冻结资产、会话、目标和只读执行参数；已有 AssetID 不被覆盖。
- `internal/adapters/postgres/v31_permissions_live_test.go:212` `v31ExecRun`：通过真实 `exec.Service` 与 PostgreSQL Adapter 运行同步查询。
- `internal/adapters/postgres/v31_e2e_live_test.go:226` `v31SeedE2E`：固定大整数、小数、时间和 NULL 样本。
- `internal/adapters/postgres/v31_e2e_live_test.go:243` `v31SnapshotText`：把快照转为独立可比较文本矩阵。
- `internal/adapters/postgres/v31_runtime_live_test.go:195` `v31WaitTerminal`：按 RunID 等待终态，拒绝错误归属。

## 维护边界

- C31-05 的新真库用例全部复用 canonical `v31CatalogFixture`，没有新增集群启动实现。
- 既有历史 live 文件仍有各自启动器；本包不跨线重写或删除，避免扩大回归面。
- 后续新增只读生命周期用例优先加入上述三个 top-level 入口，共享 seed、resolver、terminal 和 CSV helper。
- 复跑脚本按 top-level 名称筛选，不依赖子测试顺序；每个子测试仍可独立执行。
