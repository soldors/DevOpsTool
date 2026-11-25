# C3341 · 列契约、接口与调用方

## 当前接口

- `internal/core/model.go:75`：`Column{Name, TypeName}` 是快照列定义；本包未增删字段或改变 JSON 名称。
- `internal/core/result/view.go:84`：`View.Columns()` 返回快照列定义切片；排序/筛选使用零基列位置。
- `internal/core/export/export.go:29`：`Request.Columns []int` 是导出投影，`nil` 为全部列；`Order []int` 是快照原始行号。
- `internal/core/exec/service.go:21`：执行 Request 不含 UI 列模型，只冻结 Target、SQL、Preview 和 Timeout。

## 调用方与共享点

- 主工作树 `cmd/opstool/ops_windows.go:295` 构造 `export.Request`，当前传 `TargetPath`、`snap.raw`、`view.Order`、`IncludeHeader`，未传 `Columns`。
- DeepSeek 若增加列投影，应传零基快照位置；重复列名按位置区分，数值/时间继续传原始字符串。
- `cmd/opstool` 属共享窗口过程，Core 未修改；列选择 UI、输入路由和持久化模型交 Codex/DeepSeek。
- 本包真库测试使用固定列序 `id,amount,label,happened_at` 与 `label,id` 投影，独立 reader 已验证。

## 变更边界

- 无列 schema 变更、无调用方迁移、无全局状态变化。
- 后续若改 `Column` 字段或 `Request.Columns` 语义，必须同时给出 adapter、result、export、应用调用方和 CSV 预期 diff；不能只在 Core 单侧修改。
