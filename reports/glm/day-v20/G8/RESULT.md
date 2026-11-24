# G8 · API 凭据绑定失败后恢复 · RESULT

Status: PASS

Evidence: INJECT|checks/G8-run.log

## 结论（真实回环三类计数）

- **引用不存在** → kind="invalid" · "凭据引用不存在"，零出站。
- **字段不符**（UserPass 缺 password）→ kind="invalid" · "凭据缺少字段: password"，零出站。
- **恢复合法引用** → 回环 200。
- 合成秘密零泄漏（错误消息不含 g8-synth-key）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV20G8CredentialBindFailureRecovery' -v` → exit 0。

（检查点前移。）
