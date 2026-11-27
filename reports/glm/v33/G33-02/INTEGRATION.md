# G33-02 INTEGRATION · 集成说明

## 交付物
- tasks/long-run-v33/drivers/glm/v33-local-api-presets.ps1：预设诊断态截图驱动
  （err 成功；404/timeout 停摆已记账）。
- reports/glm/v33/G33-02/checks/：E1–E10 十组证据；PROGRESS.csv 50 行（48 PASS + 2 PARTIAL）。

## 与前包衔接
- start = v33-G33-01-end；G33-03 起 start = 本包 end（v33-G33-02-end）。
- 剪贴板读回驱动复用稳定（连续两次命中 masked 摘要）。

## 机检
每五轮 -RequireCheckpoint 退出 0；最终 48 PASS + 2 PARTIAL。
