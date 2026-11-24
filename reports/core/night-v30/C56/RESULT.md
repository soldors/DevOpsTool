# C56 · 中英分号与空白

Status: PASS
Evidence: BUILD|checks/c56-tests-amd64.log
Evidence: LOCAL|checks/c56-exits.txt

## 验收

新增中英文本、CRLF 与混合换行：ASCII `;` 才是顶层分隔符，全角 `；` 保留为普通字符；字符串内全角分号不特殊处理。语句区间回切原 UTF-8 字节。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^TestNight30C56' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；合成脚本。生产代码未改。
