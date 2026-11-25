# C33-05 INTEGRATION · 下游只读联合接入

## 入口与数据契约

| 下游消费 | 正常入口 | 冻结归属 | 最小参考 |
| --- | --- | --- | --- |
| 连接可用性 | `postgres.Adapter.Ping` | Target + Secrets；错误分类且脱敏 | `v33_startup_config_live_test.go:13` |
| 目录浏览 | `browse.Service.Start` + `postgres.Adapter` | BrowseID、SessionID、Generation、目录层 | `v33_consumer_contracts_live_test.go:21` |
| SQL 捕获 | `sqltext.Locate` | UTF-8 字节 Start/End 与原脚本 Text | `fixture/consumer-contract.json` |
| 只读执行 | `exec.Service.Run/Start` + `postgres.Adapter.RunQuery` | RunID、SessionID、Generation、Target、SQL、Permission | `v33_lifecycle_live_test.go:21` |
| 结果消费 | `result.New/Filter/Sort/Page/Rows` | 同一不可变 ResultSnapshot 与原始行 Index | `v33_result_export_paths_live_test.go:23` |
| CSV 导出 | `export.Service.Start/StartSync` | TransferID、冻结 Order/Columns、同一快照 | `v33_result_export_paths_live_test.go:23` |
| 退出 | `exec.Service.Close`、`export.Service.Close`、`browse.Service.Close` | 取消所属任务并等待；关闭后 ErrState | `v33_recovery_live_test.go:17` |

## 事件消费规则

- Run：`connecting → running →（cancel-requested）→ terminal`；终态成功才携带 `*exec.Result`。
- Browse：`loading → ready/failed/canceled`；旧代次或已取消结果不得进入新目录来源。
- Export：`running → succeeded/failed/canceled`；取消/失败保旧目标并清理临时文件。
- 所有事件按 ID 单调 `Seq`；消费者同时核对 `SessionID` 与 `Generation`，旧代次直接丢弃。
- 订阅回调不得阻塞；UI 自行投递到主线程。

## 联合夹具

- `fixture/run.ps1`：从任意目录运行七组 live 用例，输出独立 JSONL；本次 42 pass、0 fail。
- `fixture/reproduce.ps1`：复现启动失败、权限脱敏和五种执行终态；本次三组各 6 pass、0 fail。
- `fixture/PERMISSIONS.md`：角色矩阵、只读与脱敏边界、未验条件。
- `fixture/consumer-contract.json`：目录键、语句范围、单元格、导出事件、关闭错误最小形状。

## Codex/UI 线审核点

- 确认同步首事件 `connecting` 与现有窗口事件投递兼容；无需改公开签名。
- 共享窗口过程、输入分发、全局状态、依赖与其他线路代码不在本线变更内。
- C3535 Win7 TARGET 仍缺授权目标机；前台对话框、网格与剪贴板未由 Core 操作。
- 候选源码、PE、SHA256 和实际冒烟见 `checks/C3592-candidate-source.md`；不得代用户分发。
- 整线 `-RequireComplete` 已通过，C33-05 为 READY 50/50；end 标签在最终文档提交后同步到 HEAD。
