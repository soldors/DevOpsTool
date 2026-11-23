# G2 · SSH 双会话指纹确认归属
## 状态：PASS
## 层级：STATE
双会话独立指纹确认/接受关闭弹层/变更阻断不提供就地接受——全 PASS（TestNV17G2DualSessionFingerprint）。
p.changed=true 时标题转"主机指纹已变化（已阻断）"，仅保留 hostkey-reject 关闭入口，策略不变。
