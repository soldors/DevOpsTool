# night-v30 Core 文件索引

| 批次 | 项目 | 状态 | 检查点 |
| --- | --- | --- | --- |
| 01 | C1 | PASS | `94fae6664a28302de378f41be9f26355f3ae1f56` |
| 01 | C2 | PASS | `c4ed8c96538ce830f21376edad621a2c6d61e2a3` |
| 01 | C3 | PASS | `fabd571b7b981b0f211307fa645d4d7131b94909` |
| 01 | C4 | PASS | `c4314d0f7ce18d454be32ccf70930ebb22336f52` |
| 01 | C5 | PASS | `55ce0e3db33f34f8dd51e7a0fc247050c099b1e2` |

## 复用夹具

- PostgreSQL：`snapshot_test.go` 的 `fakeRows/fd/intFD/target`；`postgres_types_live_test.go` 的隔离 PG16 时间/数值/CSV 链路。
- result：`view_test.go` 的 `buildSnapshot/col`；`night30_compare_test.go` 的时间/数值总序属性。
- export：`commit_order_test.go` 的阶段注入；`stage_boundary_test.go` 的取消/截止/提交闩锁。

下一项：C6。所有证据与报告留本地。
