# V1403 · INTEGRATION（SQL 原生保存对话框与中文输入验收）
- start `v14-V1403-start`=V1401-end；end `v14-V1403-end`。无新增生产源码（复用 v7/v8/v9 IME/查找/导出 + v11 IME 入口）。
- 接口：`applyIMECommit`/`beginInputComposition`/`cancelInputComposition`、`imeShouldAppend`/`dedupWMChar`/`surrogatePairToRune`、`findMatches`/`findStep`/`selectionAfterFindClose`、`writeCSV`（覆盖确认）、`TestD53*` 模态。
- 复验：`go test -run 'TestV901|TestD52|TestV805|TestV705|TestV605|TestD53|TestV803|TestCSV' -v`；`-keyboardprobe`。待实机：真实中文 IME/原生另存为/125%/RDP。
