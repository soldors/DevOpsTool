# V1005 · INTEGRATION（真实中文 IME、SQL 查找和 Scintilla 焦点）

## 包起止与范围

- start：`v10-V1005-start` = `d9f11fd`；end：`v10-V1005-end`
- 本包无生产源码改动（复用 v9 IME 归属 + v7 查找）；证据 `reports/deepseek/v10/V1005/`。

## 关键接口

- 复用：`inputTarget`/`beginInputComposition`/`applyIMECommit`/`cancelInputComposition`（v8/ui_v8_sql_input）、`imeCompose`/`handleIME`（ime_windows，DeepSeek 所有本线）、`findMatches`/`selectionAfterFindClose`/`runUsesUserSelection`（v7 ui_v7_sql_find）、`imeShouldAppend`/`imeConsumeTwice`/`surrogatePairToRune`（v9 ui_v9_sql_ime）。

## 共享接线（Codex，复核）

- `applyTextToFocus`/`applyBackspaceToFocus` 需含 `sql-find-input`/`filter`/`sql-obj-search`；`ime_windows handleIME` 提交经 `applyIMECommit`（目标一致才写入）。本线提供的 v9 判定可被调用。

## 复验顺序

```powershell
go build ./...; go test ./...
go test -run 'TestV901|TestD52|TestV805|TestV705' -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -keyboardprobe
# 真实 IME：交互桌面启用微软拼音手动走查
```

## 待实机

- 真实中文 IME（候选/提交/取消）；真实 125%/多屏/RDP。
