# G27 · 资产迁移版本保护 · RESULT

Status: PASS

Evidence: INJECT|checks/G27-run.log

## 结论

旧格式冷重开+迁移+写入失败保留旧配置+重试

## 命令与退出码

定向回归：`TestNV30G9AssetCredentialReopen` → exit 0。

（检查点前移。）
