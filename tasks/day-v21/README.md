# OpsTool day-v21 长任务

以本地集成 `6d90269` 的产品代码开工，派发标签 `day-v21-follow-up-base`。DeepSeek、GLM 各 5 个主任务和 5 个候补，共 20 项。Core 正在独立完成 day-v20，联审后由 Codex 对齐基线和回归。 [上一轮联合评审](../day-v20/integration-review.md) · [Core 现行任务](../day-v20/core.md)

| Agent | 分支 | 工作树 | 任务书 | 整线提示词 |
| --- | --- | --- | --- | --- |
| DeepSeek | `day-v21-deepseek` | `.cache/day-v21/deepseek-ui` | [D1–D10](deepseek.md) | [复制 DeepSeek](prompt-deepseek.txt) |
| GLM / ZCode | `day-v21-glm` | `.cache/day-v21/glm-modules` | [G1–G10](glm.md) | [复制 GLM](prompt-glm.txt) |

## 执行边界

- 按 [机器所有权](ownership.json) 改动。DeepSeek 负责实验 UIA 与 SQL 的窗口交互，GLM 负责非 SQL 页面与本线安全驱动。共有路由和构建由 Codex 负责。Core 的 `internal/core/result`、`internal/core/export`、`internal/core/sqltext` 仍归 day-v20 Core，所需联调记录最小复现。
- 已获独占前台授权且能确认测试进程、窗口和 owner 时，才执行前台驱动。两线的桌面步骤串行排期；可在等待时执行回环、注入和候补。保护现有 TLS、主机信任、权限和文件覆盖语义。
- 首项过机检后持续执行。每项从正常入口做真实路径验证、定向回归或记录环境缺口。前序证据只作基线，当前任务需要新增实际能复跑或核对的证据。各线完成可执行项后独立提交 FINAL 汇总。

## 收件检查

每项独立提交 `reports/<线路>/day-v21/<ID>/RESULT.md` 和所引用的本项证据。写一次 `Status: PASS|PARTIAL|BLOCKED` 中的实际单值，以及一行或多行 `Evidence: 层级|checks/相对文件`。报告注明操作系统与架构、验证层级、命令、退出码、补测步骤。机检 READY 表示交付结构合格。真实目标系统、前台、模拟和注入各自分列。

```powershell
pwsh -NoProfile -File "D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1" -Queue day-v21 -Agent DeepSeek -Task D1
pwsh -NoProfile -File "D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1" -Queue day-v21 -Agent GLM -Task G1
```

参考现有的用户 HTML 与界面设计规范，以及 DevTools 源码对照。 [HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md) · [DevTools 对照](../long-run-v7/devtools-reference.md)
