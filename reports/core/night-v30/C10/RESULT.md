# C10 · SQL 字符串与注释

Status: PASS
Evidence: BUILD|checks/c10-tests-amd64.log
Evidence: BUILD|checks/c10-tests-386.log
Evidence: LOCAL|checks/c10-exits.txt

## 验收

新增 C10 语料并复用 `TestDay27C7DeterministicCorpus`：

- 普通单引号双写转义、E 字符串反斜杠转义与反斜杠 CRLF 续行。
- 普通字符串反斜杠不额外转义；双引号标识符 `""`；行注释 CRLF。
- 可嵌套块注释内 semicolon 不拆分。
- 未闭合字符串按既有契约消费到脚本结尾；独立错误选区只返回选区字节，不把选区外正确语句拼入。

所有输出回切原脚本字节且保持 UTF-8 边界。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^(TestNight30C10|TestDay27C7DeterministicCorpus)' -count=1 -v       # amd64: 0
GOARCH=386 go test ./internal/core/sqltext -run '^(TestNight30C10|TestDay27C7DeterministicCorpus)' -count=1 -v # 0
```

环境：Windows、Go 1.26.1、amd64/386；合成脚本。生产代码未改。
