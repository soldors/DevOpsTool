# C40 · CSV 首行为空字段

Status: PASS
Evidence: BUILD|checks/c40-tests-amd64.log
Evidence: LOCAL|checks/c40-exits.txt

## 验收

新增原始字节与标准 reader 对照：单列空串序列化为空行（reader 跳过），多列全空写 `,`，无 header 空行仅 CRLF，空投影写零字段 CRLF。BOM 与原始 CRLF 计数保持，不改变既有 CSV 契约。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C40' -count=1 -v   # 0
```

环境：Windows amd64、Go 1.26.1；临时文件与合成快照。生产代码未改。
