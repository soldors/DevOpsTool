# C55 · Fuzz 回归种子

Status: PASS
Evidence: BUILD|checks/c55-fuzz-numeric.log
Evidence: BUILD|checks/c55-fuzz-sql.log
Evidence: LOCAL|checks/c55-numeric-exits.txt
Evidence: LOCAL|checks/c55-sql-exits.txt

## 验收

新增本轮边界小语料：相邻大整数、高精度小数、千位指数、负零、NaN/Inf/非法小数；连续美元符、组合字符 tag、emoji、未闭合字符串、全角分号、WITH/嵌套注释。数值 fuzz 验证反对称/传递性，SQL fuzz 验证区间、UTF-8 与所有光标定位。

## 命令与退出码

```text
go test ./internal/core/result -run '^$' -fuzz '^FuzzNight30C55Numeric$' -fuzztime=10s # 0，80,651 次
go test ./internal/core/sqltext -run '^$' -fuzz '^FuzzNight30C55SQL$' -fuzztime=10s # 0，793,249 次
```

环境：Windows amd64、Go 1.26.1；输入分别有界 2048/1024 字节。原始退出码与日志已保留。
