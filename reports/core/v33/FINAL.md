# OpsTool v33 Core 整线 FINAL

## 结论

- 责任范围：PostgreSQL、目录、SQL 分词、结果、执行与 CSV Core；轮次 C3351–C3600，共 250 轮。
- C33-01：50 PASS；C33-02：50 PASS；C33-03：50 PASS；C33-04：49 PASS、1 PARTIAL（C3535 无授权 Win7 目标机）。
- C33-05：50 PASS；可运行夹具、失败复现、权限说明、消费者契约和封存机检均已完成。
- 实际 250 行对账见 `reports/core/v33/RECONCILIATION.csv:1`：249 PASS、1 PARTIAL（C3535）。
- 代码、证据与候选全部留本地；未推送、合并、部署或分发。

## 生产变更与证据

| 范围 | 变更 | 主要证据 |
| --- | --- | --- |
| 目录 | `internal/core/browse/browse.go:62` 引入目录层作用域，`:89` 分代次/目录维护归属，`:190` 支持按会话取消 | C33-01 `FINAL.md`、`INTEGRATION.md`、50 行台账 |
| SQL 分词 | `internal/core/sqltext/sqltext.go:32` 增加空语句/未知指令诊断，`:46` 诊断入口不改变旧切片语义 | C33-02 `FINAL.md`、`INTEGRATION.md`、50 行台账 |
| 结果 | `internal/core/result/view.go:98` 排序改为唯一值预解析与整数秩，`:149` 同步交换行序和秩 | C33-03 `checks/C3486-C3490-performance.jsonl`、`checks/C3499-resource-metrics.ps1` |
| CSV | `internal/core/export/export.go:237`/`:250` 区分 Flush/Close 阶段；`replace_windows.go:19`/`:25` 保留扩展重命名与旧版回退 | C33-04 `checks/C3511-C3515-stages-before.jsonl`、修后证据、`FINAL.md` |
| 执行 | `internal/core/exec/lifecycle.go:49`/`:54`/`:147` 在 worker 启动前发布 `connecting`，快速查询不再漏首事件 | C33-05 `checks/C3561-C3565-lifecycle-matrix-before.jsonl`、修后 JSONL |
| x86 测试 | `internal/core/sqltext/v33_properties_test.go:20` 用平台 `int` 上界构造大偏移 | C33-05 `checks/C3580-x86-before.jsonl`、`checks/C3580-x86.jsonl` |

## 联合验证

- 全量非缓存回归：19 个包、1,509 个命名 pass 事件、1,504 个唯一测试名、0 fail；`reports/core/v33/C33-05/checks/C3576-full-regression.jsonl`。
- 生命周期压力：单核 100 次 Start/Close；8 worker × 40 次并在 CPU 1/2/4 运行；`C3577-single-core-pressure.jsonl`、`C3578-multi-core-pressure.jsonl`。
- Race：7 个所有权包、444 个命名 pass、0 fail；`C3579-race.jsonl`。
- x86：7 个所有权包、444 个命名 pass、0 fail；`C3580-x86.jsonl`。
- PG15.3/PG16.3 回环：角色、只读事务、写拒绝、脱敏、断线恢复、目标切换、取消/超时、64 列结果与 CSV 路径均有正常入口证据。
- 独立联合夹具：42 个命名 pass、0 fail；`C33-05/checks/C3596-independent-fixture.jsonl`。

## 资源与候选

- 10,000 × 64 快照：640,000 单元格，GC 后 heap delta 54,909,120 字节；查询 217.5 ms。
- 同快照导出：15,806,954 字节，93.9 ms，关闭后无临时文件。
- 25 个任务返回 2,500 行，671.1 ms，后端计数回到 0；20 次失败后 20 次成功，1,017.4 ms 达到稳态。
- 候选源码 SHA：`c72134ad82aaf1e833cd83b3c73ad69329433ff2`；Go 1.26.1，`CGO_ENABLED=0`，`-trimpath`。
- AMD64：PE32+，SHA256 `450ce0cdd34482c655deac3cb72986fc8df4f61ff4e45b97a22490e1eaac630c`，GDI 冒烟退出 0。
- x86：PE32，SHA256 `d135ba5fb9645eaafdf94b255775f5443a8a6b4e35193e6a0da1d30e34767cde`，GDI 冒烟退出 0。
- 候选路径与原始冒烟：`C33-05/checks/C3592-candidate-source.md`、`C3592-smoke-amd64.txt`、`C3592-smoke-x86.txt`。

## 下游交接

- 可独立重跑：`reports/core/v33/C33-05/fixture/run.ps1`。
- 失败复现：`reports/core/v33/C33-05/fixture/reproduce.ps1`。
- 权限与脱敏：`reports/core/v33/C33-05/fixture/PERMISSIONS.md`。
- 最小消费者契约：`reports/core/v33/C33-05/fixture/consumer-contract.json`。
- 跨线变更边界：`reports/core/v33/C33-05/checks/C3595-cross-line-changes.md`。

## 未验条件与收口

- C3535 保持 PARTIAL：无授权 Win7 目标机或执行通道。
- 未操作前台文件对话框、结果网格、剪贴板；共享窗口过程、输入分发、全局状态、依赖和其他线路代码未修改。
- 未对真实外部 PostgreSQL、生产 TLS 证书或独立目标机做认证；性能仅代表本机合成回环夹具。
- `v33-C33-05-end` 已创建；整线 `-RequireComplete` 实跑通过：C33-01 READY 50/50、C33-02 READY 50/50、C33-03 READY 50/50、C33-04 READY_WITH_GAPS 50/50、C33-05 READY 50/50。
- 首次通过时标签 SHA 为 `bf0800ecf2d78cf2aacaceeda3360af3afa347a2`；最终文档提交后标签同步到新 HEAD 并再次机检。
