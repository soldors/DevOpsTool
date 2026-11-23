# V805 · INTEGRATION（自绘输入和中文 IME 宿主）

## 包起止与范围

- start：`v8-V805-start` = `efd07ed`；end：`v8-V805-end`
- 新增 `cmd/opstool/ui_v8_sql_input_windows.go(+_test)`；`reports/deepseek/v8/V805/`。未改 Codex 的 `ime_windows.go`/`interaction_windows.go`。

## 关键接口（本线 + 复用）

- `beginCompose(kind,sessionID)`、`commitCompose(composeTarget,currentFocusKind) (kind,ok)`、`shouldCancelComposition(reason) bool`、`dedupWMChar(prev,cur,isRepeat) (emit,last)`、`runIgnoresFindHighlightInExec(...)`。
- 复用：`imeCompose(cur,next,kind)`（Codex `ime_windows.go`）；`applyTextToFocus`/`applyBackspaceToFocus`（Codex `interaction_windows.go`，v7 已接线 `sql-find-input`/`filter`/`sql-obj-search`）。

## 接线（Codex，已就位，本包复核）

- 组合开始（WM_IME_STARTCOMPOSITION）建议记录 `beginCompose(focusKind, sessionID)`；WM_IME_END/切换上下文按 `shouldCancelComposition` 清理；提交时用 `commitCompose` 判焦点一致再 `applyTextToFocus` 追加一次。`imeCompose` 已是提交纯逻辑核心。
- 手测复验：见 FINAL D639 步骤。

## 兼容边界

- 运行归属：`runCurrent` 先 `clearFindSelection`，查找高亮不成为执行片段。Scintilla 原生子树独立，自绘焦点环在客户区。IME/交互路由属共享，本线只提供可测判定。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV805|TestD52|TestV705' -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -keyboardprobe
```

## 待实机

- 真实中文 IME（D639）、Win7/10 实输（D640）。
