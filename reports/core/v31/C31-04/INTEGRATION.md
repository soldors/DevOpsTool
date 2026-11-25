# C31-04 INTEGRATION · CSV 提交与故障接线

## Core 变更面

- 生产代码零改动；`internal/core/export` 的现有 API、事件载荷和错误分类不变。
- 新增编码、Windows、阶段、并发、容量、产品链测试及 PG15/PG16 真库导出测试。
- 证据、异常状态表与复跑脚本位于 `reports/core/v31/C31-04/`。
- 未修改公共窗口过程、输入分发、全局状态、依赖或构建配置。

## 应用接线

- 现有调用入口为主工作树 `cmd/opstool/ops_windows.go:295`：以 `TargetPath`、`snap.raw`、`view.Order`、`IncludeHeader` 构造 `export.Request`。
- 100%/125% 都不需要新增 DPI 参数；UI 缩放不得进入快照、列投影或行序。
- 显示排序改变时传当前 `view.Order`；已经冻结的请求不因后续视图操作重排。
- `Columns` 需要投影时传零基快照列位置；不要按显示名或 float64 重建值。
- 每个 TransferID 只接受一个终态；失败/取消显示分类错误，不把旧目标内容当作新导出成功。

## 失败与取消处理

- replacement 前的 `ErrCanceled`、`ErrTimeout`、`ErrStorage` 均保留旧目标；UI 可立即重试。
- replacement 已成功后即使上下文随后取消，也保持 `succeeded` 和已提交文件。
- Windows 普通 `os.ReadFile` 不共享删除，可能在替换时返回占用错误；需要持续读旧版本的消费者必须显式共享 `FILE_SHARE_DELETE`。
- 共享删除读者看到的是旧句柄完整版本，新路径看到新完整版本；不允许读取 `.part`。
- Race 检测器工具链缺项保持 BLOCKED，不能用普通并发 PASS 冒充竞争验证。

## Codex 合并与回归

1. 直接合并本线新增测试、报告和脚本，不涉及共享线冲突。
2. 复跑 `TestV31C31Export`、`TestV31C31WindowsFS`、`TestV31C31Stages`、`TestV31C31Concurrency`、`TestV31C31Capacity`、`TestV31C31ProductChain`。
3. 使用 `OPSTOOL_PG_LIVE=1` 与 live 标签复跑 `TestV31C31ExportLive`，保留 PG15.3/PG16.3 双版本日志。
4. 执行 `checks/rerun-c31-04.sh` 或等价的整包回归、vet、amd64/386 构建和 SHA256 核对。
5. 在 gcc 可用的受支持工具链上补跑 C3298；不要把 386 列为 Race 支持架构。

## 验收状态

- `status.ps1 -Package C31-04 -RequireCheckpoint`：50/50，PASS=49、PARTIAL=0、BLOCKED=1。
- 整包 Core/PostgreSQL：14 个包、600 个命名测试/子测试通过；vet 无输出；live 标签编译通过。
- Windows amd64/386 构建成功，候选 SHA 与 C31-03 相同。
- 包末 `-RequireComplete` 在 `v31-C31-04-end` 建立后执行。
- C31-05 从该 end 继续，不把本包 BLOCKED 自动改写为 PASS。
