# D3527 · 隐藏/禁用节点不接受不适用的 Invoke — PASS
`TestV32UIADisabledNodeRejectsInvoke`：
- 运行中再次 Invoke 执行 → runID 不变、runningSession 不变（未产生第二个运行）。
- 运行结束后 Invoke 停止 → 不产生新 runID（对空闲会话无效）。
结论：禁用/不适用状态的动作被拒绝，不会造成双运行或空停。
