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
| 04 | C31 | PASS | `c0dd87271335133b53195d2c182377195d71b97d` |
| 04 | C32 | PASS | `9a690b6b28b4136a52fe21cb945deba9cb8c1417` |
| 04 | C33 | PASS | `0f4da776bfb2aca2efcffb93371d1c4d280de0be` |
| 04 | C34 | PASS | `815a1048761d7812cee504547a3122aa63d724f3` |
| 04 | C35 | PASS | `c2b972d3d80171c5d295999db941302162a0163d` |
| 05 | C36 | PASS | `44d5bf2446581b04155df76f914ab4db3fcc96ff` |
| 05 | C37 | PASS | `335075e4737fca3867bdc72b1b76a99229660383` |
| 05 | C38 | PASS | `2f554c79d09e678af51f3d7a0c9e9c13e1fc298d` |
| 05 | C39 | PASS | `83ef883b62c91e87a6a72690a97bfe769bfb57fe` |
| 05 | C40 | PASS | `bf4f1a8dda2b680c7a602e6b28347b29bf1b4b37` |
| 06 | C41 | PASS | `dce5eeee3ea0a7170d505518f3cdf08f4e6d914d` |
| 06 | C42 | PASS | `55838f5c05f3d6e2716096c89b9ac1db34ef0af0` |
| 06 | C43 | PARTIAL | `76b7086c2ddacfc2bb2ccc09873ddfe2f18fdd41` |
| 06 | C44 | PARTIAL | `553784800eacc4ddf4b36f5156f4bfa9913ef3c7` |
| 06 | C45 | PARTIAL | `0e1c84e26c77d7e9bd2d571ac20a6dd04fc666c0` |

## 复用夹具

- PostgreSQL：`snapshot_test.go` 的 `fakeRows/fd/intFD/target`；`postgres_types_live_test.go` 的隔离 PG16 时间/数值/CSV 链路。
- result：`view_test.go` 的 `buildSnapshot/col`；`night30_compare_test.go` 的时间/数值总序属性。
- export：`commit_order_test.go` 的阶段注入；`stage_boundary_test.go` 的取消/截止/提交闩锁；`night30_stage_test.go` 的 deadline 阶段；`night30_freeze_test.go` 的视图冻结。
- sqltext：`night30_boundary_test.go` 的 dollar/字符串/注释边界；`corpus_property_test.go` 的 UTF-8 区间属性；`night30_selection_test.go` 的全偏移选区矩阵。
- postgres：`night30_live_test.go` 的共享隔离 PG16 预览、取消、prepared 与组合链路夹具；`night30_retry_live_test.go` 的握手超时；`night30_errors_test.go` 的分类/脱敏。
- export：`night30_csv_stress_test.go` 的空行、宽表与 Windows 打开读取者边界；`night30_stage_test.go` 的手动提交 deadline。

第一轮 30 项已完成；下一轮从 C16 开始。所有证据与报告留本地。
