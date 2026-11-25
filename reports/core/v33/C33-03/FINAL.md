# C33-03 FINAL · 结果快照、总序与宽表消费

## 结论

- 轮次 C3451–C3500：50/50 PASS，0 PARTIAL，0 BLOCKED。
- 结果快照保持只读；NULL、空串、短行、重复列名、精确十进制、时间时刻、稳定 RowID 与原始 Index 均有独立回归。
- 排序热路径改为“唯一值解析一次 + 等价秩稳定排序”，公开 API 与比较/筛选语义不变。
- PG15.3 与 PG16.3 真库字段、时区偏移、Unicode 和截断标记在本机隔离回环通过。
- 代码、证据和候选均留本地；未推送、合并或部署。

## 生产变更

- `internal/core/result/view.go:98`：`View.Sort` 预先校验全部键，按每个键收集唯一单元格文本，仅解析唯一值一次。
- `internal/core/result/view.go:149`：`rankedOrder.Swap` 同步交换行顺序和各键秩，保证稳定排序及筛选后重排正确。
- `internal/core/result/view.go:192`、`:205`：数值、时间、非法值与 NULL 沿用原总序；等价数值表示和同一时刻共享秩。
- 未修改 `CompareCells`、`MatchCell`、`Page`、`RowID`、导出服务、共享 UI、入口路由或依赖。

## 同语义性能对照

样本为 10,000 行 × 20 列混合数值/时间/非法文本宽表；旧比较器保留在测试文件中。最终数据见 `checks/C3486-C3490-performance-before.jsonl`、`checks/C3486-C3490-performance-after.jsonl` 与可复测脚本 `checks/C3499-resource-metrics.ps1`。

| 场景 | 旧 ns/op | 新 ns/op | 旧 B/op | 新 B/op | 旧 allocs/op | 新 allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| C3486 千行基线 | 2,693,008 | 407,551 | 319,535 | 49,906 | 11,600 | 818 |
| C3487 万行排序 | 30,963,811 | 2,277,471 | 3,418,995 | 254,307 | 122,998 | 40 |
| C3488 万行过滤 | 2,186,683 | 2,021,472 | 81,920 | 81,920 | 1 | 1 |
| C3489 多次分页 | 375,774 | 392,573 | 203,296 | 203,292 | 9,907 | 9,907 |
| C3490 连续视图替换 | 19,843,183 | 1,436,005 | 2,510,480 | 353,668 | 86,996 | 736 |

过滤与分页未改生产路径，差异处于本机计时噪声范围；排序身份、顺序和分配有确定改善。脚本复跑见 `checks/C3499-resource-metrics-rerun.txt`。

## 验证

- 全量非缓存回归：16 个包通过，1,447 个命名 pass 事件（1,442 个唯一测试名），0 fail；`checks/C3500-full-tests.jsonl`。
- `go vet ./...`：退出 0，无输出；`checks/C3500-vet.txt`。
- PG15 server_version_num=150003、PG16=160003；真实协议字段证据 `checks/C3481-C3485-protocol-fields.jsonl`。
- 失败与入参：未知列、过期源行、取消视图、并发读快照、空范围均保持旧视图、原快照与目标文件；`checks/C3491-C3495-failure-boundaries.jsonl`。
- 对外精度、身份、冻结样本和资源示例均可独立执行；`checks/C3496-C3500-handoff.jsonl`。
- Windows amd64/386 构建成功，两个候选 GDI 冒烟退出 0，均输出 `PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed`。

## 候选

构建时源码 SHA：`ef3223c11166c7faaa03a180c857a0f177843bd7`；工具链 `go1.26.1 windows/amd64`，`CGO_ENABLED=0`，`-trimpath`。

| PE | 架构 | 本地路径 | SHA256 |
| --- | --- | --- | --- |
| PE32+ | AMD64 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-03/opstool-amd64.exe` | `de2922187f14cde8380e95f366327e27bd2e87845ff3f660293beac6e76fc153` |
| PE32 | x86 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-03/opstool-x86.exe` | `c2a37d7b89955ae902303554d58e773fc51c49425f4a77312d2b35e9ec3da7f0` |

PE 判定见 `checks/C3500-pe.txt`；源码、工具链与哈希原文见 `checks/C3500-source-sha.txt`、`checks/C3500-toolchain.txt`、`checks/C3500-candidate-sha256.txt`。

## 参考与未验条件

- DevTools R03 `internal/ui/components/datagrid_filter.go:183` 的 `VisibleDataIndices`：采纳原始行与可见顺序分离；OpsTool 对应 `View.order`、`PageRow.Index` 与 `RowID`。
- DevTools R03 `internal/modules/sql_query/result_nav.go:52` 的 `shiftResultSet`：参考结果集边界归一；本包保持 `Page` 既有越界收敛契约。
- DevTools R03 `internal/exportio/exportio.go:45` 的 `WriteAtomic`：参考取消时保留目标文件；本包仅验证视图导出的取消/过期输入，不修改导出实现。
- 未操作前台结果网格、Scintilla 或系统剪贴板；可见选择、焦点和复制由 Codex/UI 线复核。
- 未在独立目标机或其他操作系统复跑；性能数字仅代表本机 Windows amd64 合成夹具。
- 本包未重跑 amd64 Race；并发快照读由 8 个 goroutine 的普通回归覆盖，Race 工具链不作为本包声明项。
