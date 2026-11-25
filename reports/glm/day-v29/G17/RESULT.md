# G17 · SQL 追踪只读展示 · RESULT

Status: PASS

Evidence: INJECT|checks/G17-run.log

## 结论

慢 API cancelWindowWork 回收

定向回归：`TestNV30G3SlowAPICancelOnClose`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G3SlowAPICancelOnClose' -v` → exit 0。

（检查点前移。）
