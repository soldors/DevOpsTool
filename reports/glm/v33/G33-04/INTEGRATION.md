# G33-04 INTEGRATION · 集成说明

## 交付物
- reports/glm/v33/G33-04/checks/：E1–E10 十组证据（JSON 事件流 + 真机转录 + 截图）。
- PROGRESS.csv：50 行 = 49 PASS + 1 PARTIAL。

## 与前包衔接
- start = v33-G33-03-end；G33-05 起 start = 本包 end（v33-G33-04-end）。
- 嵌入 PG 只读回环复用稳定（OPSTOOL_PG_LIVE=1）。
- 资产表单 LOCAL 坐标教训：以真实截图坐标（(104,745)）驱动，勿用旧版假设坐标。

## 机检
每五轮 -RequireCheckpoint 退出 0；最终 49 PASS + 1 PARTIAL。
