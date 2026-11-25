# C3350 · Core 终验与 Codex 交接

## 交付状态

- C3301–C3350 共 50 轮：48 PASS、0 PARTIAL、2 BLOCKED。
- 本包生产代码 0 改动；新增 5 个测试文件，覆盖双版本权限、取消/超时、池恢复、同数据结果、CSV、截断、混合取消和阶段恢复。
- 全量 Core/PostgreSQL：14 包、611 个命名测试/子测试通过；vet 无输出；live 三组 22 个命名用例通过。
- Windows amd64/386 构建成功，SHA 与 C31-04 相同：`edb6db5b...2a70`、`d28e0746...af7a`。

## 真实缺项

- C3333：amd64 Race 缺完整链接工具链；gcc 不存在，Zig 链接缺 `WaitOnAddress`、`WakeByAddressSingle`、`WakeByAddressAll`。
- C3334：windows/386 明确不支持 Race。
- 当前无 Win7 SP1 x86 目标机；仅检查 `-Win7` 构建入口与说明，未声称新实机结果。
- 未执行 RDP、锁屏、真实 IME、Narrator、实体按键或独立 Win10/Win11；本包无 UI 改动。

## 跨线事项

- `internal/core/audit/query.go:140` 的 `sqlPreview` 参数未写入 `Record.SQLPreview`；最小复现与建议 diff 见 `C3309-audit-handoff.md`。审计属 GLM 线，Core 未修改。
- 应用导出调用仍为 `cmd/opstool/ops_windows.go:295`；列投影、DPI 和窗口过程如需调整交 Codex/DeepSeek。

## Codex 合并建议

1. 直接合并本线 5 个测试文件、报告和 `checks/rerun-c31-05.sh`；无生产 API、依赖、构建配置或共享线冲突。
2. 复跑定向生命周期、全量 Core/PostgreSQL、PG15.3/PG16.3 live、vet、amd64/386 构建与 SHA256。
3. 在完整 Race 工具链上补 C3333；386 保持不支持记录。
4. 保留 C3298/C3333/C3334 的 BLOCKED 语义，不用普通并发或编译通过替代检测器证据。
5. 整线 `reports/core/v31/FINAL.md` 汇总五包标签、测试、产物、实机边界和交接。
