# C39 · 空标记和位置参数

Status: PASS
Evidence: BUILD|checks/c39-tests-amd64.log
Evidence: LOCAL|checks/c39-exits.txt

## 验收

复跑确定性语料：`$$` 空 tag、`$1/$2` 位置参数、`foo$bar$` 标识符相邻美元符与中文 tag 均得到预期语句数和字节区间；参数不会误作 dollar quote。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^(TestDay27C3PostgresDialectBoundaries|TestDay27C7DeterministicCorpus)$/(position_parameters|empty_dollar|parameters|identifier_dollar|unicode_dollar)' -count=1 -v
# 0
```

环境：Windows amd64、Go 1.26.1；合成脚本。生产代码未改。
