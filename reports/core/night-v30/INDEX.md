# night-v30 Core 文件索引

| 批次 | 项目 | 状态 | 检查点 |
| --- | --- | --- | --- |
| 01 | C1 | PASS | `94fae6664a28302de378f41be9f26355f3ae1f56` |
| 01 | C2 | PASS | `c4ed8c96538ce830f21376edad621a2c6d61e2a3` |
| 01 | C3 | PASS | `fabd571b7b981b0f211307fa645d4d7131b94909` |
| 01 | C4 | PASS | `c4314d0f7ce18d454be32ccf70930ebb22336f52` |
| 01 | C5 | PASS | `55ce0e3db33f34f8dd51e7a0fc247050c099b1e2` |
| 02 | C6 | PASS | `93d9fbacf0029d0f1143647bbc2182369f9039c1` |
| 02 | C7 | PASS | `9269fde795a425aea9ff5d2a2a0b72d011efa958` |
| 02 | C8 | PASS | `90d72e489c35c3855bff48cce0a1f554e291a5e7` |
| 02 | C9 | PASS | `8670d410999337abb47326d8e79577fb855d45c5` |
| 02 | C10 | PASS | `c61fe1b6b8c202de1c07d2bf9ee32e66c70ad299` |
| 03 | C11 | PASS | `994c4263555930c028b67e2028eedaac831bd2db` |
| 03 | C12 | PASS | `e750afb664c34316c01d88c19e4755972c798429` |
| 03 | C13 | PASS | `7d98111ae2a08103521c3f9e5cf198e94645cdf7` |
| 03 | C14 | PASS | `82d8601cd08ee7f29034406c3bdbdec6a564c3a0` |
| 03 | C15 | PASS | `ee500cae8c825180d249f3b99239bd67c2b6b452` |

## 复用夹具

- PostgreSQL：`snapshot_test.go` 的 `fakeRows/fd/intFD/target`；`postgres_types_live_test.go` 的隔离 PG16 时间/数值/CSV 链路。
- result：`view_test.go` 的 `buildSnapshot/col`；`night30_compare_test.go` 的时间/数值总序属性。
- export：`commit_order_test.go` 的阶段注入；`stage_boundary_test.go` 的取消/截止/提交闩锁；`night30_stage_test.go` 的 deadline 阶段；`night30_freeze_test.go` 的视图冻结。
- sqltext：`night30_boundary_test.go` 的 dollar/字符串/注释边界；`corpus_property_test.go` 的 UTF-8 区间属性；`night30_selection_test.go` 的全偏移选区矩阵。
- postgres：`night30_live_test.go` 的共享隔离 PG16 预览、取消、prepared 与组合链路夹具。

下一项：C31（第一轮候补）；C16 留待第二轮。所有证据与报告留本地。
