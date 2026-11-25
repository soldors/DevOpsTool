# C3546–C3550 CSV 接口交接

## 可复用样例

- `internal/core/export/testdata/v33/cross_line_sample.json`：固定 RunID、快照列/行、显式行列投影、期望记录、63 字节长度与 SHA256 `3b9d45f5dcc4b31a45f6b1f98079f83bb6cfccf5c19c2893930bdc3709dd126a`。
- `internal/core/export/v33_handoff_test.go` 的 `Example_csvHandoffSample`：下游可独立复跑并核对样例摘要。
- 成功证据同时记录 RunID、TransferID、状态、目标路径、文件 SHA256、行数和字节数。
- 失败证据记录旧字节 SHA256、终态与目录清单，确认只剩旧目标且无 `.part`。

## 生产契约变化

- `export.flush` 与 `export.close` 从原 `export.write` 拆出，UI/日志可定位 Flush 和 Close 阶段。
- 新增私有 `createTemp` 钩子仅用于故障注入；默认仍是 `os.CreateTemp`。
- Windows `replaceTargetWith` 私有 helper 保留扩展 API 优先、旧版 rename 备用的生产行为。
- `Request`、`Outcome`、事件状态与公开 API 未增加字段；共享 UI 和输入路由未改。

## 复验入口

- 阶段修前/修后：`C3511-C3515-stages-before.jsonl`、`C3511-C3515-stages-after.jsonl`。
- Windows 路径与关闭回收：`C3516-C3520-commit-paths.jsonl`、`C3536-C3540-close-recovery.jsonl`。
- 并发与性能：`C3526-C3530-concurrency-ownership.jsonl`、`C3541-C3545-performance.jsonl`。
- amd64 Race：`C3545-race-export-package.jsonl`，使用 Zig wrapper 与 external linking。
- 包级完整回归在包报告收口时记录；候选 PE、SHA256、工具链和冒烟结果写入 `FINAL.md`。

## 未验条件

- C3535 为 PARTIAL：没有授权 Win7 目标机或执行通道，未声称 TARGET 通过；复跑条件见 `C3535-win7-target.md`。
- 未操作前台文件对话框、结果网格或剪贴板；跨线接线与可见反馈由 Codex/UI 线复核。
- 未推送、合并或部署，代码、证据和候选仅留本地。
