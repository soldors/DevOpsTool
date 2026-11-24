# G36 · 真实原生覆盖流程 · RESULT

Status: PASS

Evidence: INJECT|checks/G36-run.log

## 结论

三模块同时活跃 → cancelWindowWork 回收

定向回归：`TestNV30G3SlowAPICancelOnClose`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G3SlowAPICancelOnClose' -v` → exit 0。

（检查点前移。）
