# V1307 · INTEGRATION（中文 IME 和原生编辑焦点）
- start `v13-V1307-start`=V1305-end；end `v13-V1307-end`。无新增生产源码（复用 v7/v8/v9 IME/查找/模态 + v11 IME 入口）。
- 接口：`applyIMECommit`/`beginInputComposition`/`cancelInputComposition`、`imeShouldAppend`/`imeConsumeTwice`/`surrogatePairToRune`/`classifyInputRunes`/`dedupWMChar`、`findMatches`/`findStep`/`selectionAfterFindClose`、`TestD53*` 模态。
- 复验：`go test -run 'TestV901|TestD52|TestV805|TestV705|TestV605|TestD53' -v`；`go run ./cmd/opstool -render gdi -keyboardprobe`。待实机：真实中文 IME/125%/RDP。
