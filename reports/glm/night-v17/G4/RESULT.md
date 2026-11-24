# G4 · 生产资产 TLS 与只读状态联动 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G4-run.log

## 结论

- **用户可见字段校验**：端口非整数/超范围 → "端口必须是 1–65535 之间的整数"；缺用户名密码 → "请填写用户名和密码"。
- **现行生产门禁**：envProd 联动 TLSMode 强制 `verify-full`、Environment=production、ReadOnly=true；保存后 assets 重开读回一致（摘要 `env=production tls=verify-full readonly=true`）。
- **回环连接错误类别**：受控本地关闭端口（127.0.0.1 动态端口）→ testLiveConnection 正常入口 → connect 服务异步测试 → 终态回投 UI `连接失败 · 无法连接到服务器，请检查地址、端口与网络`（错误文案经服务层 Scrub 脱敏）。
- **保存失败重试**：persistConnection 凭据写入失败回滚语义沿用 D57/D58 既有回归。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G4ProdTLSReadOnly' -v` → exit 0（见证据日志）。

## 观察值

- 关闭端口拨号即时拒绝（无 10s connect_timeout 等待），终态 State=failed、errKind=address 类别。
- 界面只读角色提示与 assets 记录 ReadOnly 一致。

## 补测条件

无（真实嵌入式 PostgreSQL 成功连接与只读会话确认由 DeepSeek D8 LOOPBACK 证据覆盖，本项验收件为错误类别与门禁联动，已全取证）。
