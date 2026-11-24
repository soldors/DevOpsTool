# C21 · 多键排序与稳定行号

Status: PASS
Evidence: BUILD|checks/c21-tests-amd64.log
Evidence: LOCAL|checks/c21-exits.txt

## 验收

新增重名列、多列升降、相等键、缺列/缺尾单元格和 NULL 用例。NULL 最小，同键稳定；每条输出 RowID/Index 始终指向原快照行，短行不被排序修改。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestNight30C21' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；合成快照。生产代码未改。
