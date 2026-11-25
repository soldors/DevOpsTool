# D3529 · 瞬时启停全序列与合并 — PASS
`TestV32UIARapidStartStopSequence`：
- 空闲→运行中：产生 enabled/name 计划（未合并）；
- 运行中→空闲：产生反向计划；
- 首尾比较（空闲→空闲）：零计划 ⇒ 中间态在连续发布中被合并，不会重复通知。
