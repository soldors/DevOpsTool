# V1105 · INTEGRATION（SQL 中文输入、查找和模态焦点闭环）

## 包起止与范围

- start：`v11-V1105-start`=`24ec141`；end：`v11-V1105-end`
- 无新增生产源码（复用 v7/v8/v9 输入/查找/IME 逻辑）；证据 `reports/deepseek/v11/V1105/`。

## 关键接口（复用）

- 输入组合：`applyIMECommit`/`beginInputComposition`/`cancelInputComposition`（v8）；`imeCompose`/`handleIME`（ime_windows）。
- 查找：`findMatches`/`findStep`/`selectionAfterFindClose`/`runUsesUserSelection`（v7）；查找条 `paintFindBar`。
- 模态：`TestD53*` 焦点陷阱/回焦。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV901|TestD52|TestV805|TestV705' -v
go run ./cmd/opstool -render gdi -keyboardprobe
# 真实 IME：交互桌面微软拼音手动走查
```

## 待实机

- 真实中文 IME、真实 125%、混合 DPI/RDP。
