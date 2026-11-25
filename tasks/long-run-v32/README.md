# OpsTool v32 · GLM 五包开发队列

GLM / ZCode 连续执行 5 个大任务包，每包 50 轮，共 250 轮。本轮覆盖非 SQL 模块与相关服务，从 G3351 编到 G3600。

产品基线 `5e55a30b5ce668dd4b6d45ec660fbbe94e134068`。派发标签为 `v32-baseline`。专用工作树 `D:/Codes/DevOpsTool/.cache/long-run-v32/glm-modules`，分支 `v32-glm`。v31 归档起点 `7f7e055a0fd92078d1159e9556871ea78288c31b` 保留供只读复核。

v31 首包留有 50 条台账，后四包各 5 条，且部分已有行的引用、编号和断言待校正。第一包与末包把可复用的旧证据映射到本轮实际用例。按原轮次保留未覆盖条目及验收状态。

| 包 | 轮次 | 主要交付 |
| --- | --- | --- |
| [G32-01 v31 证据复核与五模块验收夹具](G32-01.md) | G3351–G3400 | 交付 v31 旧证据的逐轮映射、可复跑隔离工作台和五模块基线。优先修复测试假通过与泄漏，保留真实证据缺项。 |
| [G32-02 API 编辑、请求快照与持久化恢复](G32-02.md) | G3401–G3450 | 沿用户正常入口交付工作稿、保存、受保护发送、响应归属与失败恢复。回环夹具须记录真正收到的内容和取消 ACK。 |
| [G32-03 SSH/SFTP 生命周期与文件提交](G32-03.md) | G3451–G3500 | 交付信任、目录代次、分阶段取消、原子文件提交与原生另存为矩阵。失败路径以旧目标字节、临时文件及实际终态为断言。 |
| [G32-04 审计、SQL 追踪与资产耐久恢复](G32-04.md) | G3501–G3550 | 交付可冷重开的记录、稳定详情身份、真实摘要复制，以及 AssetID 与凭据迁移回滚。持久化证据使用独立读回与旧字节校验。 |
| [G32-05 多模块关停、目标机和候选收口](G32-05.md) | G3551–G3600 | 从同窗真实应用入口证明 API、SSH、SFTP 同时活跃后的关停、冷重开和审计唯一性。交付明确到源码、架构和环境的候选。 |

[复制整线提示词](prompt-glm.txt) · [执行约定](contract.md) · [机检包定义](packages.json) · [文件所有权](ownership.json)

[同批 DeepSeek 队列](README-deepseek.md)

## 查看进度

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/.cache/long-run-v32/glm-modules/tasks/long-run-v32/status.ps1" -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32"
pwsh -NoProfile -File "D:/Codes/DevOpsTool/.cache/long-run-v32/glm-modules/tasks/long-run-v32/status.ps1" -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32" -Package G32-01 -RequireCheckpoint
pwsh -NoProfile -File "D:/Codes/DevOpsTool/.cache/long-run-v32/glm-modules/tasks/long-run-v32/status.ps1" -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32" -RequireComplete
```

`READY` 表示本包 50 轮均已提交且状态为 PASS。`READY_WITH_GAPS` 表示台账完整，仍有 PARTIAL 或 BLOCKED 项。机检核对引用与证据结构。Codex 进一步核对断言、正常入口及实际运行条件。
