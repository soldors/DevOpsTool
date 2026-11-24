# C8 · 结果快照冻结

Status: PASS
Evidence: BUILD|checks/c8-tests-amd64.log
Evidence: BUILD|checks/c8-tests-386.log
Evidence: LOCAL|checks/c8-exits.txt

## 验收

新增 `internal/core/export/night30_freeze_test.go` 并复用 `TestC4StartFreezesOrderAndColumns`、`TestC4ViewIndicesDriveRealCSV`。

- 异步导出在 running 闩锁处冻结 Order/Columns；之后修改调用切片、对视图追加空筛选并改排序，CSV 仍为发起时顺序和列。
- 空筛选视图导出仅 BOM + 表头 CRLF。
- 合成截断预览固定为 `core.PreviewRowLimit`（10000）行，CSV 恰好表头 + 10000 行，首末行与原快照一致。
- 底层快照内容与 Index 不变。

## 命令与退出码

```text
go test ./internal/core/export -run '^(TestNight30C8|TestC4StartFreezesOrderAndColumns|TestC4ViewIndicesDriveRealCSV)' -count=1 -v       # amd64: 0
GOARCH=386 go test ./internal/core/export -run '^(TestNight30C8|TestC4StartFreezesOrderAndColumns|TestC4ViewIndicesDriveRealCSV)' -count=1 -v # 0
```

环境：Windows、Go 1.26.1、amd64/386；临时目录与合成快照。生产代码未改。
