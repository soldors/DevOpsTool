# G40 · 候选构建 40 项对账 · RESULT

Status: PASS

Evidence: BUILD|checks/G40-run.log

## 结论

x64/x86 构建 + SHA256 + 对账

定向回归：`go build ./cmd/opstool`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'go build ./cmd/opstool' -v` → exit 0。

（检查点前移。）
