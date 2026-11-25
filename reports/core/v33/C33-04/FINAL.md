# C33-04 FINAL · CSV 导出阶段、并发提交与落盘诊断

## 结论

- 轮次 C3501–C3550：49 PASS，1 PARTIAL，0 BLOCKED；C3535 因缺少授权 Win7 目标机保持 PARTIAL。
- 冻结行列投影、BOM/CRLF/RFC 4180、公式防护、临时文件阶段、取消终态、同目标并发、关闭回收和独立读回均有正常入口证据。
- 生产修复：Flush 与 Close 从 `export.write` 拆为 `export.flush`、`export.close`；Windows 扩展重命名与旧版备用路径保持原行为并可通过私有 helper 注入验证。
- 代码、证据和候选均留本地；未推送、合并或部署。

## 实际修复

- `internal/core/export/export.go:67`、`:79`、`:220`：新增私有 `createTemp` 故障注入钩子，默认仍为 `os.CreateTemp`。
- `internal/core/export/export.go:237`：Flush 失败改为 `export.flush`，不再与普通写入混淆。
- `internal/core/export/export.go:250`：Close 失败改为 `export.close`，临时文件仍先关闭再清理。
- 修前复现见 `checks/C3511-C3515-stages-before.jsonl`；修后五阶段与包回归见 `checks/C3511-C3515-stages-after.jsonl`、`checks/C3511-C3515-export-regression.jsonl`。
- `internal/core/export/replace_windows.go:19`、`:25`：`replaceTargetWith` 保留扩展 API 优先及四类旧版回退错误，生产 `replaceTarget` 只负责绑定真实系统调用。

## 文件与并发验证

- Windows 真实读句柄：无 delete sharing 时替换失败且旧读者/旧字节不变；有 delete sharing 时旧读者不变、路径获得完整新 CSV；`checks/C3516-C3520-commit-paths.jsonl`。
- 取消覆盖写入前、首次进度、Sync 后、提交中和完成后；提交阶段完成后取消不篡改成功终态；`checks/C3521-C3525-cancel-stages.jsonl`。
- 同路径双任务、不同路径、一成功一取消、旧终态晚到、同步/异步交错均保持 TransferID 归属和完整文件；`checks/C3526-C3530-concurrency-ownership.jsonl`。
- 任务前关停、在途关停、提交中关停、立即新服务重开和真实锁冲突重试均通过；`checks/C3536-C3540-close-recovery.jsonl`。

## 性能与 Race

| 场景 | 本机结果 | 证据 |
| --- | --- | --- |
| 10,000 行 × 20 列导出 | 15.244241 ms/op，10,492,339 B/op，70,048 allocs/op，2,210,074 字节 | `checks/C3541-C3545-performance.jsonl` |
| 4 MiB 单元格 | 8.326584 ms/op，32 allocs/op，精确读回 | 同上 |
| 取消到终态 | 782.2 µs，旧目标保留 | 同上 |
| 4 路并发 10k 宽表 | 67.1484 ms，合计 8,840,296 字节 | 同上 |
| amd64 Race | 全 export 包通过，Zig wrapper + external linking | `checks/C3545-race-export-package.jsonl` |

## 全量验证

- 全量非缓存回归：16 个包通过，1,506 个命名 pass 事件（1,501 个唯一测试名），0 fail；`checks/C3550-full-tests.jsonl`。
- `go vet ./...`：退出 0，无输出；`checks/C3550-vet.txt`。
- Windows amd64/386 构建成功；两个候选 GDI 冒烟退出 0，均输出 `PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed`。
- 跨线样例：固定 RunID、显式行列投影、63 字节 CSV 与 SHA256 `3b9d45f5dcc4b31a45f6b1f98079f83bb6cfccf5c19c2893930bdc3709dd126a`；`internal/core/export/testdata/v33/cross_line_sample.json`、`checks/C3546-C3550-handoff.jsonl`。

## 候选

构建时源码 SHA：`b2537ad3903e3a33f0df6e707fffe5d3421879c6`；工具链 `go1.26.1 windows/amd64`，`CGO_ENABLED=0`，`-trimpath`。

| PE | 架构 | 本地路径 | SHA256 |
| --- | --- | --- | --- |
| PE32+ | AMD64 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-04/opstool-amd64.exe` | `77e891d09f35a1615b0b3e8790aaaeb850103cda0233e8821bac7528736428aa` |
| PE32 | x86 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-04/opstool-x86.exe` | `4ff2a9bf8f5ab54a73dd057325db1c33a1a6107ece87f2b4325e495d04e88905` |

PE 判定见 `checks/C3550-pe.txt`；源码、工具链与哈希原文见 `checks/C3550-source-sha.txt`、`checks/C3550-toolchain.txt`、`checks/C3550-candidate-sha256.txt`。

## 参考与未验条件

- DevTools R03 `internal/ui/components/datagrid_filter.go:183` 的 `VisibleDataIndices`：参考原始行与可见顺序分离；OpsTool 导出继续消费冻结的 `Order`。
- DevTools R03 `internal/modules/sql_query/result_nav.go:52` 的 `shiftResultSet`：参考边界归一；本包保持现有分页/导出范围契约。
- DevTools R03 `internal/exportio/exportio.go:45` 的 `WriteAtomic`：参考先 Flush/Sync/Close 再替换及失败保旧；OpsTool 对应 `export.Service.execute`。
- C3535 PARTIAL：当前无授权 Win7 目标机或执行通道，未取得 TARGET 证据；条件与复跑步骤见 `checks/C3535-win7-target.md`。
- 未操作前台文件对话框、结果网格或剪贴板；可见反馈和跨线接线由 Codex/UI 线复核。
- 性能数字仅代表本机 Windows amd64 合成夹具，不代表独立目标机。
