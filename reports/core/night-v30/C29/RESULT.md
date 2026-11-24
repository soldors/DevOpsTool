# C29 · 双架构的 CSV/比较一致性

Status: PASS
Evidence: BUILD|checks/c29-tests-amd64.log
Evidence: BUILD|checks/c29-tests-386.log
Evidence: LOCAL|checks/c29-exits.txt

## 验收

同一 1000 行数值夹具经排序、范围筛选和真实 CSV 导出，在 amd64/386 得到完全相同 SHA256 `13e774e9676936a315c491b835a56ad54f54df36168a9ed4436decad48901136`、505 行、6587 字节及相同首末原行号。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C29' -count=1 -v # amd64: 0
GOARCH=386 go test ./internal/core/export -run '^TestNight30C29' -count=1 -v # 0
```

环境：Windows、Go 1.26.1、amd64/386；临时文件与合成快照。
