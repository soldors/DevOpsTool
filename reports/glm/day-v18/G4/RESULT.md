# G4 · 生产资产表单与只读权限的真实口径 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G4-loopback-run.log

## 结论（回环真库 PostgreSQL 16，嵌入式二进制）

- **表单约束**：envProd 联动强制 verify-full + 只读（connectionInput 生成记录断言）；字段校验沿用 D57/D58 口径。
- **生产资产回环连接**：verify-full 对无 TLS 回环库 → 用户可见 `连接失败 · TLS/证书校验失败，请检查服务器证书配置`（生产约束口径真实呈现，错误类别=TLS）。
- **测试资产（最小权限角色 opstool_ro，仅 SELECT 授权）**：连接测试 → `连接成功 · 74 ms · 会话只读`。
- **真实只读查询**：SELECT 2 行经应用同型查询服务（coreexec.Service + ReadOnlySession pg 适配器）返回。
- **写拒绝**：INSERT → `只读会话拒绝写入，操作被服务器回滚`（服务端真实回滚）。
- 凭据经隔离 DPAPI 数据目录（v708Live TempDir），密码不进日志。

## 命令与退出码

`OPSTOOL_PG_LIVE=1 go test ./cmd/opstool/ -run 'TestNV18G4ProdAssetReadonlyLoopback' -v` → exit 0（7.9s，见证据日志）。

## 补测条件

生产 TLS 证书链的真库（需带证书的回环 PG 实例）与窗口前台实拍——非阻塞项；本项验收件（可复验表单访问/字段约束/回环连接与权限结果）已全取证。
