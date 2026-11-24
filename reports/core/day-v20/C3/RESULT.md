# C3 · SQL 选区字节边界和语句定位

Status: PASS
Evidence: INJECT|checks/c3-before.log
Evidence: INJECT|checks/c3-after.log
Evidence: INJECT|checks/c3-after-386.log
Evidence: INJECT|checks/c3-package-amd64.log
Evidence: BUILD|checks/c3-vet.log

## 结论

- 修复前选区端点落在中文或补充平面字符内部时，`Locate` 会把 UTF-8 字符切开，返回非法字节片段。
- 确定规则：先把端点夹取到 `[0, len(script)]`；`selStart` 向下对齐到最近 rune 起点，`selEnd` 向上对齐到最近 rune 终点。选区是否成立在端点对齐前按原始 `selEnd > selStart` 判定，反向选区仍按光标处理。
- 返回值继续满足 `Text == script[Start:End]`，保持 F5/Ctrl+Enter 的选区首条语句、光标所在/下一条/最后一条语义。
- 新增中文、emoji、选区起点/终点、光标、负/越界、反向选区和注释选区回归；sqltext 包既有字符串分号、dollar quote、嵌套注释测试全部通过。

## 实际环境

- Windows 11 专业版 build 26300；Go go1.26.1。
- amd64/x86 合成脚本测试；无前台、数据库或网络依赖。

## 修复前与修复后

- 修复前：`TestC3SelectionEndInsideUTF8` 返回 `"SELECT '中\xf0"`，`TestC3SelectionStartInsideUTF8` 返回 `"\x9f\x98\x80'"`，命令退出 1。
- 修复后：amd64/x86 `TestC3` 全部通过；sqltext 包全量通过。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^TestC3' -count=1 -v   # before: 1
go test ./internal/core/sqltext -run '^TestC3' -count=1 -v   # after amd64: 0
GOARCH=386 go test ./internal/core/sqltext -run '^TestC3' -count=1 -v   # after 386: 0
go test ./internal/core/sqltext -count=1   # 0
go vet ./internal/core/sqltext   # 0
```

## DevTools 参考

参考 `8970b93` 的 `internal/modules/sql_query/script_exec.go`：`executionSQLScript` 在后台执行前冻结选区，`byteOffsetOfRune`/`lineColumnAt` 明确区分 rune 与 byte，`splitSQLStatementSpansDialect` 保留源字节起点。OpsTool 的 Scintilla 契约本来就是字节偏移，因此只参考单位边界和源切片原则，没有引入 DevTools 的 rune 转换或扫描器。

## Codex 联调清单

- UI 已向 `sqltext.Locate` 传 Scintilla 字节偏移；Core 未改窗口、快捷键或 SQL 执行权限。
- 若后续编辑器适配层开始传 rune 偏移，必须在适配层先转换，不能依赖本次边界对齐替代单位转换。
