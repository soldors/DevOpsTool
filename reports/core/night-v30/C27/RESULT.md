# C27 · SQL 声明序列和光标边界

Status: PASS
Evidence: BUILD|checks/c27-tests-amd64.log
Evidence: LOCAL|checks/c27-exits.txt

## 验收

新增 WITH+SELECT、行注释、dollar 文本和多语句脚本：分句文本/字节区间正确，所有光标偏移返回 canonical Statement，内部 semicolon 不误切，选区回切原 UTF-8。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^TestNight30C27' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；合成只读脚本。生产代码未改。
