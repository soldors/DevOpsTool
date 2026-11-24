# C57 · CSV 注入防护范围

Status: PASS
Evidence: BUILD|checks/c57-tests-amd64.log
Evidence: LOCAL|checks/c57-exits.txt

## 验收

复用公式语料：`=、+、@、Tab、CR、LF` 及前导空格后的公式加单引号；严格十进制负数（含大整数、小数、指数）保持原值；`-1/2`、`-abc`、不完整指数加前缀。中间换行由 CSV 引号规则处理，不额外改值。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestC10FormulaGuardAndNegativeOriginals$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；离线合成单元格。
