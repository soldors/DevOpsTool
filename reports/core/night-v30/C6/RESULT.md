# C6 · CSV 取消截止

Status: PASS
Evidence: BUILD|checks/c6-tests-amd64.log
Evidence: BUILD|checks/c6-tests-386.log
Evidence: BUILD|checks/c6-stress-amd64.log
Evidence: LOCAL|checks/c6-exits.txt

## 验收

新增 `internal/core/export/night30_stage_test.go`，复用 `c9NewService/c9LargeSnapshot/c5WriteOldTarget` 夹具，以 context deadline 和阶段闩锁替代随机时序。

分别覆盖写入首行后、Flush 后、Sync 后以及已进入 Rename：

- 前三处截止返回 `ErrTimeout`、终态 `failed/ErrTimeout`，旧目标字节不变，无 `.part`，终态一次。
- 已进入提交后截止仍提交完整新文件并 `succeeded`，符合既有提交所有权边界。
- 同步入口实际等待 deadline，非依赖固定 sleep 推断阶段。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C6' -count=1 -v       # amd64: 0
GOARCH=386 go test ./internal/core/export -run '^TestNight30C6' -count=1 -v # 0
go test ./internal/core/export -run '^TestNight30C6' -count=20 -cpu=1,2,4 # 0
```

环境：Windows、Go 1.26.1、amd64/386、`CGO_ENABLED=0`；临时文件与合成快照。生产代码未改。
