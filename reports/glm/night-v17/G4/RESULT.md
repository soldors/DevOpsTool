# G4 · 生产资产 TLS 与只读状态联动
## 状态：PASS
## 层级：STATE+DISK
envProd 联动 TLSMode 升级 verify-full/只读标记/持久化重开读回——全 PASS（TestNV17G4ProdTLSReadOnly）。
connectionInput 生成记录 → persistConnection 落盘 → assets.Get 读回 TLS/ReadOnly 一致。
