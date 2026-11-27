# G33-05 INTEGRATION · 集成说明

## 交付物
- reports/glm/v33/G33-05/checks/：E1–E10 十组证据；PROGRESS.csv 50 行（37 PASS + 13 PARTIAL）。
- 行级 reports/glm/v33/FINAL.md：250 行汇总、候选清单、待接线与未验证实机。

## 与前包衔接
- start = v33-G33-04-end；本包 end = 整线末端（末包 end 必须为分支 HEAD）。
- 候选由用户手工分发；Codex 负责本地审查与合并。

## 机检
每五轮 -RequireCheckpoint 退出 0；行级收口以 -RequireComplete 验证（G3850）。
