# G30 · 旧资产与旧凭据重开 · RESULT

Status: PASS

Evidence: INJECT|checks/G30-run.log

## 结论

资产冷重开读回一致

定向回归：`TestNV30G9AssetCredentialReopen`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G9AssetCredentialReopen' -v` → exit 0。

（检查点前移。）
