# C11 · 跨 UTF-8 光标定位

Status: PASS
Evidence: BUILD|checks/c11-tests-amd64.log
Evidence: BUILD|checks/c11-tests-386.log
Evidence: LOCAL|checks/c11-exits.txt

## 验收

新增 `internal/core/sqltext/night30_selection_test.go`，复用既有 UTF-8 选区与随机语料夹具。

- 对含中文、补充平面 `😀`、组合字符、CRLF 的脚本遍历所有光标偏移及所有 `start:end` 选区组合。
- 返回值必须回切原字节、有效 UTF-8、起止位于 rune 边界；无选区时返回 canonical Statement。
- 正向选区取首条语句；反向选区按既有规则从 `selStart` 光标定位；补充平面内部光标不切开字符。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^(TestNight30C11|TestC3Selection|TestC3Cursor|TestDay27C7BoundedRandomScripts)' -count=1 -v       # amd64: 0
GOARCH=386 go test ./internal/core/sqltext -run '^(TestNight30C11|TestC3Selection|TestC3Cursor|TestDay27C7BoundedRandomScripts)' -count=1 -v # 0
```

环境：Windows、Go 1.26.1、amd64/386；合成脚本。生产代码未改。
