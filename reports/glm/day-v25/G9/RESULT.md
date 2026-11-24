# G9 · API 环境和资产配置保存恢复 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G9-run.log

## 结论（newLiveSendWindow 口径）

- 引用失效 → kind="failed" · "凭据服务不可用"（零出站）。
- 修正（写入凭据）→ 回环 200。
- 资产冷重开读回一致（G9-c 段）。凭据引用时序已记录。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G9EnvAssetSaveRecover' -v` → exit 0。

（检查点前移。）
