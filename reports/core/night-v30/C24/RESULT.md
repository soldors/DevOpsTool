# C24 · CSV 编码互操作

Status: PASS
Evidence: BUILD|checks/c24-tests-amd64.log
Evidence: LOCAL|checks/c24-exits.txt

## 验收

复用独立 reader 与字节投影测试：UTF-8 BOM、CRLF、引号翻倍、Unicode、嵌入 CRLF/裸换行、空字段、重复/空列、空数据和截断预览均符合现行格式；Outcome 行数/字节与文件一致。

## 命令与退出码

```text
go test ./internal/core/export -run '^(TestC10CSVIndependentReader|TestDay27C8IndependentCSVProjections)$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；临时文件与合成快照。
