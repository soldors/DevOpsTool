# V901 · INTEGRATION（自绘输入与真实中文 IME）

## 包起止与范围

- start：`v9-V901-start` = `26d12b0`；end：`v9-V901-end`
- 新增 `cmd/opstool/ui_v9_sql_ime_windows.go(+_test)`；`reports/deepseek/v9/V901/`。未改 Codex 的 `ime_windows.go`/`interaction_windows.go`。

## 关键接口（本线 + 复用 v8）

- 本线（纯逻辑）：`imeShouldAppend`/`imeConsumeTwice`/`repeatedKeyIndependent`/`surrogatePairToRune`/`classifyInputRunes`/`utf16WellFormed`。
- 复用 v8：`inputTarget()`/`beginInputComposition()`/`applyIMECommit(text)`/`cancelInputComposition()`；`ime_windows` `handleIME`/`imeCompose`。

## 需 Codex 共享输入接线（复查结论：v8 已就位）

- STARTCOMPOSITION → `beginInputComposition`；COMMIT → `applyIMECommit`（目标变更丢弃）；END/blur/module-switch/tab-switch → `cancelInputComposition`。本包**无需新增必改**；如需将本线纯逻辑并入判定可调用上述函数。
- 复验：`go test -run 'TestV901|TestD52|TestV805'`；交互桌面按 FINAL 手测。

## 兼容边界

- `composeTarget.module` 隔离，SQL 字段不写 GLM 字段；Scintilla 原生子树自管 IME；自绘组合随 blur 取消。无生产行为变更（仅加测试判定）。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV901|TestD52|TestV805' -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -keyboardprobe
```

## 待实机

- 真实中文 IME（候选窗/提交/取消）、前台截图、RDP、多屏、真实系统 DPI、Win7/Win10。
