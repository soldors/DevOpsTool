# C25 · CSV 投影与公式防护

Status: PASS
Evidence: BUILD|checks/c25-tests-amd64.log
Evidence: LOCAL|checks/c25-exits.txt

## 验收

复用列重排/重复列/显式空投影和公式夹具：标题与数据公式前缀保护；负数与严格十进制负指数保持原值；非法负号文本加前缀；NULL/空串仍写空字段。

## 命令与退出码

```text
go test ./internal/core/export -run '^(TestC4NilEmptyDuplicateAndColumnOrder|TestC10FormulaGuardAndNegativeOriginals)$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；合成快照。
