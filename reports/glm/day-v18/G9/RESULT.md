# G9 · 资产与凭据重开证据 · RESULT

Status: PASS

Evidence: LOCAL|checks/G9-run.log

## 结论（隔离 DPAPI 数据目录，真实磁盘）

- **引用有效**：凭据（KindUserPass，DPAPI SystemProtector）落盘 → 重开 ValidateRef/Resolve 成功（用户名一致、密码可解密）。
- **目标不漂移**：资产重开 Host/Port/Database/CredentialRef 逐字段一致；assets.json 字节级不变，SHA256 记录于日志。
- **损坏输入可恢复**：坏 JSON 前缀文件 → Open 报错（拒绝加载），原文件未被破坏、副本重开成功。
- 密码为合成值，不进日志。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV18G9AssetCredentialReopen' -v` → exit 0。

## 补测条件

DPAPI 跨账户隔离（不同 Windows 账户解密拒绝）需第二账户——目标机缺项口径；本项验收件（磁盘字段/落盘前后摘要/启动后读取范围）已全取证。
