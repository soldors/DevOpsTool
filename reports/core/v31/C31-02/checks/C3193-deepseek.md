# C3193 给 DeepSeek 的最小选区契约

```go
start, end := pane.Selection() // Scintilla 字节偏移，含头不含尾
if start >= 0 && start < end && end <= len(sqlText) && len(sqltext.SplitAll(sqlText[start:end])) != 1 {
    return "请选择一条 SQL 语句后再运行"
}
statement, ok := sqltext.Locate(sqlText, start, end)
if !ok {
    return "SQL 为空，无法运行。"
}
submit(statement.Text)
```

- 正向选区优先；反向选区不交换，较高端点作为光标。
- `Statement.Start/End` 是 UTF-8 字节偏移，`Text` 始终是原始切片。
- 注释/空白选区回退光标语义。
- UI 只负责把原始字节端点传入；不要先按 rune 重新计算偏移。
