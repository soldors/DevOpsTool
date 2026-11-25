# C3151 SplitAll / Locate 调用与字节口径

- `internal/core/sqltext/sqltext.go:19`：`Statement.Start/End` 是 UTF-8 字节偏移，含头不含尾，`Text == script[Start:End]`。
- `internal/core/sqltext/sqltext.go:26`：`SplitAll` 扫描全部顶层语句。
- `internal/core/sqltext/sqltext.go:40`：`Locate` 接收光标/选区字节端点；`selEnd > selStart` 为选区，否则按光标处理，反向选区不交换。
- `cmd/opstool/ops_windows.go:94-109`：读取编辑器文本与 `pane.Selection()`，先用 `SplitAll` 拒绝多语句选区，再调用 `Locate`。
- `internal/adapters/postgres/adapter.go:132-137`：执行入口再次 `SplitAll`，只允许一条语句。
- 选区端点先夹取范围，再向下/向上对齐 UTF-8 边界；注释/空白选区回退光标语义。
