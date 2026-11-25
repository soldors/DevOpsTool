# D3530 · 关闭期间不可换到另一实例数据 — PASS
`TestV32UIAClosedClientNoCrossInstance`：
- A 关闭后其 provider（若仍可创建）与 B 的 provider 不是同一实例；
- A 的视图仍为自身 `A-node`，B 保持 `B-node` 不变。
结论：关闭中的实例不会把客户端切到另一实例的数据。
