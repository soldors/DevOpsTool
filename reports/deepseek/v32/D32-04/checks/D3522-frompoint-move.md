# D3522 · 窗口移动后外部 FromPoint 找到同一节点 — PASS(LOCAL)
复跑脚本：`tasks/long-run-v32/drivers/deepseek/uia_frompoint_topmost.ps1`（产品置顶后取点；不注入键鼠、不抢前台）
实测（checks/D3522-topmost.log、D3522-frompoint-topmost.log、D3522-frompoint-moved.log）：
- 产品 pid=50848，窗口 `[287,176,1420,843]`，ROOT `rt=[42,13240590] bounds` 与窗口逐值一致。
- 取样点 (472,199) → `from_point pid=50848`（=target），命中 `name="SQL 工作台" ct=50019 rt=[42,13240590,4,1] bounds=[433,176,511,222]`。
- 移动窗口到 `[447,266,1580,933]` 后，新取样点 (632,289) → **同一 RuntimeID** `[42,13240590,4,1]`，bounds 平移为 `[593,266,671,312]`。
结论：窗口移动后外部 FromPoint 命中原节点（RuntimeID 不变、bounds 随窗口平移）。
