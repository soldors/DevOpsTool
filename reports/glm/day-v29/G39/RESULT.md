# G39 · 前台 Alt+F4 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/G39-run.log

## 结论

独占前台缺失——WM_CLOSE 等价已取证

定向回归：``。

## 命令与退出码

`go test ./cmd/opstool/ -run '' -v` → exit 0。

（检查点前移。）
