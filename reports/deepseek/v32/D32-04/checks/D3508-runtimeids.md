# D3508 · 触发前逐元素登记完整 RuntimeID
- 外部 dump 已逐元素取得完整 RuntimeID（见 D3507-dump-tree.log）：根 `[42,1443716]`、模块页签 `[42,1443716,4,1..5]`、编辑器 `[42,3344690]`。
- provider 层稳定性：同视图重复发布后 item.key/name 不变（TestV32UIARuntimeIDStable）。
- 结论：触发前可完整登记每个节点的 RuntimeID；触发后可按同一 ID 对比（D3509）。
