# C33 · 无行结果

Status: PASS
Evidence: BUILD|checks/c33-adapter-amd64.log
Evidence: BUILD|checks/c33-export-amd64.log
Evidence: LOCAL|checks/c33-exits.txt

## 验收

复用既有夹具验证合法空 SELECT 保留列定义、0 行且不截断；无字段命令结果进入 Notice。空数据 CSV 分别验证有/无 header：BOM 保留，有 header 写表头，无 header 仅 BOM，Outcome 数据行为 0。

## 命令与退出码

```text
go test ./internal/adapters/postgres -run '^(TestZeroRowsIsLegal|TestCommandOnlyResult)$' -count=1 -v   # 0
go test ./internal/core/export -run '^TestDay27C8IndependentCSVProjections$/^empty_data' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；合成快照。生产代码未改。
