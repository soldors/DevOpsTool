# G31 · API/资产中文 IME · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G31-run.log

## 结论

键盘注入取证（真实 IME 需独占前台）

定向回归：`TestNV30G7CompactKeyboardDispatch`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G7CompactKeyboardDispatch' -v` → exit 0。

（检查点前移。）
