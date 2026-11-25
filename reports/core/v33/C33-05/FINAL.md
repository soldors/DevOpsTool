# C33-05 FINAL · 只读服务联调、故障预算与交付

## 结论

- 轮次 C3551–C3600：50 PASS、0 PARTIAL、0 BLOCKED；夹具、复现、权限说明、整线 FINAL 与封存清单均已交付。
- 生产修复：执行服务在 worker 启动前同步发布 `connecting`，快速查询不再漏首事件；公开 API 未变。
- 测试可移植性：SQL 大偏移属性测试按平台 `int` 上界构造，x86 不再编译溢出。
- 全部代码、证据和候选留本地；未推送、合并或部署。

## 联调覆盖

| 组 | 实际交付 | 证据 |
| --- | --- | --- |
| C3551–C3555 | 正常资产、错库、断线恢复、角色不符、坏端口 | `checks/C3551-C3555-startup-config.jsonl` |
| C3556–C3560 | PG15/PG16 最小权限、只读事务、写拒绝、密码脱敏 | `checks/C3556-C3560-permissions-readback.jsonl` |
| C3561–C3565 | 成功、空、失败、取消、超时与 UI 事件序列 | `checks/C3561-C3565-lifecycle-matrix.jsonl`；修前 `-before.jsonl` |
| C3566–C3570 | 池复用、坏连接恢复、目标切换、旧代次丢弃、并发关闭 | `checks/C3566-C3570-recovery-ownership.jsonl` |
| C3571–C3575 | 64 列快照筛选、精确排序、取消保旧、后续任务 | `checks/C3571-C3575-result-export-paths.jsonl` |
| C3576–C3580 | 全量回归、单/多核压力、Race、x86 | `checks/C3576-full-regression.jsonl` 至 `C3580-x86.jsonl` |
| C3581–C3585 | 查询释放、宽表峰值、导出关闭、多任务、故障稳态 | `checks/C3581-C3585-resource-metrics.jsonl` |
| C3586–C3590 | 目录身份、语句范围、单元格、导出事件、关闭错误 | `checks/C3586-C3590-consumer-contracts.jsonl` |
| C3591–C3595 | PG 二进制、候选、50 行台账契约、250 行对账、跨线边界 | `checks/C3591-pg-binaries.md` 至 `C3595-cross-line-changes.md` |
| C3596–C3600 | 独立夹具、复现脚本、权限说明、整线 FINAL、封存 | `fixture/`、`checks/C3596-runnable-fixture.md`、`checks/C3597-failure-reproduction.md` |

## 修复与回归

- `internal/core/exec/lifecycle.go:49`、`:54`、`:147`：初始态改为空，`Start` 显式发布 `connecting` 后再启动 worker；其他迁移仍按冻结状态表。
- `internal/core/exec/v33_lifecycle_contract_test.go:10`：立即完成场景仍保证首事件与连续序号。
- `internal/core/sqltext/v33_properties_test.go:20`：`halfMaxInt` 在 amd64/386 均保留大偏移语义。
- 修前连接漏事件见 `checks/C3561-C3565-lifecycle-matrix-before.jsonl`；修后 live 矩阵与 exec 全包回归均通过。
- x86 修前编译溢出见 `checks/C3580-x86-before.jsonl`；修后 7 包 444 个命名 pass。

## 性能与候选

- 10,000 × 64：640,000 单元格，heap delta 54,909,120 字节，217.5 ms。
- CSV：15,806,954 字节，93.9 ms，无临时文件残留。
- 25 任务：2,500 行，671.1 ms；20 失败 + 20 成功：1,017.4 ms；后端均回到 0。
- 候选源码 `c72134ad82aaf1e833cd83b3c73ad69329433ff2`；AMD64/x86 PE、SHA256 与退出 0 的 GDI 冒烟见 `checks/C3592-candidate-source.md`。

## 未验条件

- 无授权 Win7 目标机，C3535 TARGET 缺口继续保留。
- 未操作前台文件对话框、结果网格或剪贴板；共享入口与其他线路代码未修改。
- 未验证真实外部 PostgreSQL、生产 TLS 或独立目标机；资源数字仅代表本机合成夹具。
- `v33-C33-05-end` 已创建，整线 `-RequireComplete` 实跑通过；C33-05 为 READY 50/50。首次通过标签 SHA 为 `bf0800ecf2d78cf2aacaceeda3360af3afa347a2`，最终文档提交后同步标签并复检。
