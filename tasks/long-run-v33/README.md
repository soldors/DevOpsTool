# OpsTool v33 · 三线后续开发队列

这是当前三条线各 250 轮之后的下一批。每条线新开 5 个包，每包 50 轮，合计新增 750 轮。

完成 v33 后的任务见 [v34 三线队列](../long-run-v34/README.md)。

| 线路 | 前置任务 | 新轮次 | 拟用工作树 | 提示词 |
| --- | --- | --- | --- | --- |
| Core | v31-core 的 C3101–C3350 | C3351–C3600 | `.cache/long-run-v33/core` | [复制提示词](prompt-core.txt) |
| DeepSeek | v32-deepseek 的 D3351–D3600 | D3601–D3850 | `.cache/long-run-v33/deepseek-ui` | [复制提示词](prompt-deepseek.txt) |
| GLM | GLM v32 修复仓库中的 G3351–G3600 | G3601–G3850 | `.cache/long-run-v33/glm-modules` | [复制提示词](prompt-glm.txt) |

当前状态为待启用。Codex 复核该线前置收件、审查和适用改动后，从审定主线建立对应 v33 工作树、派发标签和首包 start。每线依各自前置条件启用。目标机缺项保留实际状态。

| 包 | 轮次 | 主要交付 |
| --- | --- | --- |
| [C33-01 PostgreSQL 目录身份与分页恢复](C33-01.md) | C3351–C3400 | 统一目录身份和页换代，落实旧页丢弃、当前层刷新和同层重试。 |
| [C33-02 SQL 选择、诊断与重复执行契约](C33-02.md) | C3401–C3450 | 完善 SQL 定位诊断的范围与分类，保留旧入口的选区语义。 |
| [C33-03 结果快照、总序与宽表消费](C33-03.md) | C3451–C3500 | 完善混合数据精度和行身份，测量并减少排序热路径的重复解析。 |
| [C33-04 CSV 导出阶段、并发提交与落盘诊断](C33-04.md) | C3501–C3550 | 落实文件阶段错误和取消终态的可辨性，修稳同目标竞争和保旧路径。 |
| [C33-05 只读服务联调、故障预算与交付](C33-05.md) | C3551–C3600 | 交付下游可直接复用的只读查询、执行、结果、导出与退出联合夹具。 |
| [D33-01 SQL 工作台恢复与缩放交互](D33-01.md) | D3601–D3650 | 完善工作台焦点恢复，处理切标签、模态和窄窗重排后的当前操作位置。 |
| [D33-02 SQL 目录、编辑与执行入口闭环](D33-02.md) | D3651–D3700 | 完善资源树键盘导航，处理旧命中和重试后的浏览与执行状态错位。 |
| [D33-03 结果检索、复制、历史和导出反馈](D33-03.md) | D3701–D3750 | 完善宽表、原值复制和历史反馈，统一结果换代后的交互和导出回焦。 |
| [D33-04 实验 UIA 语义、通知与隐私](D33-04.md) | D3751–D3800 | 扩展实验 UIA 的关键 SQL 控件语义与状态通知，验证外部事件及隐私边界。 |
| [D33-05 Windows 手测包、用户路径与回归收口](D33-05.md) | D3801–D3850 | 交付新候选检查工具与目标机手册，修复本线确认的原生兼容回归。 |
| [G33-01 API 工作稿、参数编辑与保存恢复](G33-01.md) | G3601–G3650 | 完善请求编辑、保存失败恢复和字段焦点，验证工作稿与磁盘版本归属。 |
| [G33-02 API 运行状态、故障恢复与出站保护](G33-02.md) | G3651–G3700 | 完善 API 失败诊断、截断响应和重试，按实际请求 ID 对照审计。 |
| [G33-03 SSH/SFTP 可靠性、文件与键盘路径](G33-03.md) | G3701–G3750 | 完善 SFTP 断线恢复、实际目标文件保护和键盘回焦。 |
| [G33-04 审计、追踪和连接资产的可信读回](G33-04.md) | G3751–G3800 | 完善审计与追踪检索的稳定身份和摘要可读性，补实资产迁移的旧状态保护。 |
| [G33-05 并发关窗、非 SQL 候选与整线验收](G33-05.md) | G3801–G3850 | 收敛非 SQL 模块的真实关停、异常后冷重开和同一来源的候选验收。 |

[执行约定](contract.md) · [文件所有权](ownership.json) · [机检包定义](packages.json)

```powershell
pwsh -NoProfile -File tasks/long-run-v33/status.ps1 -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v33"
pwsh -NoProfile -File tasks/long-run-v33/status.ps1 -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v33" -Package D33-01 -RequireCheckpoint
pwsh -NoProfile -File tasks/long-run-v33/status.ps1 -Agent GLM -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v33" -RequireComplete
```

队列尚未启用时会显示 `NO_WORKTREE`。收件机检与前置线路联审均由 Codex 在正式派发前核对。
