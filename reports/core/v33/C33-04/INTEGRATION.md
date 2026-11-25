# C33-04 INTEGRATION · Codex 联审交接

## 变更范围

- `internal/core/export/export.go`：新增私有临时文件创建钩子，拆分 Flush/Close 阶段操作码。
- `internal/core/export/replace_windows.go`：提取私有 `replaceTargetWith`，生产扩展 API 与旧版 rename 行为不变。
- `internal/core/export/v33_*_test.go`：冻结参数、字符协议、阶段失败、Windows 路径、取消、并发、Win7 分支、关闭回收、性能/Race、交接样例。
- `internal/core/export/testdata/v33/cross_line_sample.json`：下游可复用的固定 CSV 样例与摘要。
- `reports/core/v33/C33-04/`：50 行台账、证据、FINAL 与本交接。
- 未修改 `cmd/opstool`、公共窗口过程、输入分发、全局状态、依赖或其他线路代码。

## 消费端影响

- `Request`、`Outcome`、`Start`、`StartSync`、`Cancel`、`Close` 的公开签名和事件状态不变。
- `core.Error.Op` 更精确：普通写入 `export.write`、刷新 `export.flush`、关闭 `export.close`、同步 `export.sync`、替换 `export.rename`。
- 旧消费者若只判断 `ErrStorage` 不受影响；按操作码分类的 UI/日志可据此定位文件阶段。
- 取消在提交前保留旧目标；进入提交后允许完整提交赢并报告 succeeded；完成后 Cancel 不改变终态。
- 同目标并发不引入路径级新 API；每个 TransferID 的终态和 Outcome 独立，最终路径只能是某个任务的完整 CSV。

## 复验

- 全量回归：`CGO_ENABLED=0 go test -json -count=1 ./...`，原文 `checks/C3550-full-tests.jsonl`。
- 阶段修复：`checks/C3511-C3515-stages-before.jsonl` 与 `checks/C3511-C3515-stages-after.jsonl`。
- Windows 路径：`CGO_ENABLED=0 go test -count=1 -run '^TestV33C3516CommitPaths$' ./internal/core/export`。
- 并发归属：`CGO_ENABLED=0 go test -count=1 -run '^TestV33C3526ConcurrencyOwnership$' ./internal/core/export`。
- amd64 Race：`CGO_ENABLED=1 CC=D:/Codes/DevOpsTool/.cache/night-v30/c45-integration/zigcc-wrapper.exe go test -race -ldflags='-linkmode=external' -count=1 ./internal/core/export`。
- 跨线样例：`Example_csvHandoffSample` 与 `internal/core/export/testdata/v33/cross_line_sample.json`。

## 联审关注点

1. Flush/Close 操作码是附加精度，不改变 `ErrStorage` 分类；UI 可按需展示阶段文案。
2. `createTemp` 与 `replaceTargetWith` 都是私有测试注入点，默认生产路径未替换为模拟实现。
3. 同目标并发验证使用生产 `replaceTarget`；受控晚终态用例只在提交外围加门，不改替换语义。
4. C3535 仍为 PARTIAL；不要用本机 Windows 10 的分支注入测试替代 Win7 TARGET 结论。
5. 前台文件对话框、覆盖确认、焦点与剪贴板未验，留 Codex/UI 线复核。

## 收件

- 台账：50/50，49 PASS、1 PARTIAL、0 BLOCKED；`-RequireCheckpoint` 退出 0。
- 全量回归：16 包、1,506 命名 pass、0 fail；vet 退出 0；export 包 amd64 Race 通过。
- 候选：PE32+ AMD64 与 PE32 x86 均构建并 GDI 冒烟通过，SHA 见 `FINAL.md`。
- 分支：`v33-core`；end 标签：`v33-C33-04-end`；下一包 start：`v33-C33-05-start`。
- 未推送、合并或部署。
