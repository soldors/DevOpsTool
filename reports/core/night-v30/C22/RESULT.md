# C22 · 视图分页重算

Status: PASS
Evidence: BUILD|checks/c22-tests-amd64.log
Evidence: LOCAL|checks/c22-exits.txt

## 验收

新增 25 行视图：尾页部分返回；筛选到当前 5 行后 Page 范围/总数重算；Reset 恢复 25 行；跳末页返回 1 行；无数据页返回空。越界与 limit 边界沿用既有契约。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestNight30C22' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；合成快照。生产代码未改。
