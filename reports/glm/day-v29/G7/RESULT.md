# G7 · API URL 编辑与参数往返 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G7-run.log

## 结论

bearer 绑定回环实收 + 认证头脱敏

定向回归：`TestNV25G2AuthBindingLoopback`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G2AuthBindingLoopback' -v` → exit 0。

（检查点前移。）
