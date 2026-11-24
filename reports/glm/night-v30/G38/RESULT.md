# G38 · 终端超长输出 · RESULT

Status: PASS

Evidence: INJECT|checks/G38-run.log

## 结论

sftp-download Enter 派发 + ssh-toggle 缺口 + 审计 Esc

定向回归：`TestNV30G7CompactKeyboardDispatch`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G7CompactKeyboardDispatch' -v` → exit 0。

（检查点前移。）
