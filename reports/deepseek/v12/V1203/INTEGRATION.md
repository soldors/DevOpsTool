# V1203 · INTEGRATION（中文 IME、原生弹窗与焦点恢复）

## 包起止与范围

- start：`v12-V1203-start`=`f7b2ea6`；end：`v12-V1203-end`
- 无新增生产源码（复用 v7/v8/v9 输入/查找/IME 逻辑与 v11 IME 入口）；证据 `reports/deepseek/v12/V1203/`。

## 关键接口（复用）

- 输入组合：`applyIMECommit`/`beginInputComposition`/`cancelInputComposition`（v8）；`imeCompose`/`handleIME`（ime_windows）；v9 `imeShouldAppend`/`imeConsumeTwice`/`surrogatePairToRune`/`classifyInputRunes`/`dedupWMChar`。
- 查找：`findMatches`/`findStep`/`selectionAfterFindClose`/`runUsesUserSelection`（v7）；`paintFindBar`。
- 模态：`TestD53*` 焦点陷阱/回焦；`focusAfterPaint`。

## 复验命令

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV901|TestD52|TestV805|TestV705|TestV605|TestD53' -v
go run ./cmd/opstool -render gdi -keyboardprobe
# 真实 IME：交互桌面微软拼音手动走查
```

## 待实机

- 真实中文 IME、真实 125%、混合 DPI/RDP。
