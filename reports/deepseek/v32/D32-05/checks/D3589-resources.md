# D3589 · 多编辑器资源峰值与宽表交错、关闭无残留 — PASS
- `TestV32RepeatTabsResources`（三轮各三标签+切模块）：GDI 增量有界。
- `TestV32GDIEditAndScrollPeaks`（3 标签 + 10k 行 6 页 ×5 轮）：峰值增量 ≤ 40。
- `TestV32WideScrollFilterDetailPeak`（滚动/筛选/详情开关 ×3）：峰值有界。
- `TestV32RepeatOpenCloseBaseline`（6 轮开关）：provider 归零、GDI 回基线。
- 候选关闭后无残留进程（D3559）。
日志：checks/D3589-resource-json.log。
<!-- group8 -->
<!-- g8b -->
