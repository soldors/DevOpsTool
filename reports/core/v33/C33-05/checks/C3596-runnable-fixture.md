# C3596 可运行联合夹具

- 夹具目录：`reports/core/v33/C33-05/fixture/`，可整体复制到其他线独立目录。
- 调用入口：`run.ps1 -CoreRoot <core-worktree> -OutputDir <independent-output>`。
- 本次从 `D:/Codes/DevOpsTool` 调用，Core 工作树为 `D:/Codes/DevOpsTool/.cache/long-run-v33/core`，独立输出为 `D:/Codes/DevOpsTool/.cache/v33-fixture-independent/C33-05`。
- 实际结果：42 个命名 pass 事件、42 个唯一测试名、0 fail；原始日志见 `C3596-independent-fixture.jsonl`，脚本汇总见 `C3596-fixture-run.txt`。
- 覆盖启动配置、PG15/PG16 权限、五种执行终态、池恢复、目标切换、旧代次丢弃、并发关闭、64 列结果/导出、资源指标和消费者契约。
- `consumer-contract.json` 提供下游最小数据形状，`PERMISSIONS.md` 提供权限与脱敏边界。

脚本对 `initdb`/`pg_ctl` 直接写入的原始输出跳过 JSON 解析，但保留所有 Go 测试事件；非 JSON 行不会造成假失败。
