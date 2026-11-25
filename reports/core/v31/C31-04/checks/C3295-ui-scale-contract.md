# C3295 · 100% / 125% 应用导出调用参数抽查

## 范围

只核对现有应用调用契约，不改变窗口过程、输入分发或 DPI 设置。主工作树 `D:/Codes/DevOpsTool/cmd/opstool/ops_windows.go:293-305` 的实路径调用为：

```go
service.Start(d.live.ctx, export.Request{
    TargetPath: path, Snapshot: snap.raw, Order: view.Order, IncludeHeader: true,
})
```

`export.Request` 定义于本包 `internal/core/export/export.go`，字段只有 `TargetPath`、`Snapshot`、`Order`、`Columns`、`IncludeHeader`；没有 DPI 或 `ui_scale` 参数。`Start` 在入口冻结请求，随后 UI 缩放只影响绘制，不进入 CSV 数据契约。

| 模拟应用缩放 | 调用参数 | 冻结后的数据语义 | 结论 |
| --- | --- | --- | --- |
| 100% (`ui_scale=1.00`) | `path`、`snap.raw`、`view.Order`、`IncludeHeader=true` | 路径、同一快照指针、同一零基行序、含表头 | 与契约一致 |
| 125% (`ui_scale=1.25`) | 同一调用，无额外缩放参数 | 行序与列投影不重算，快照不重跑 | 与 100% 相同 |

## 边界与复跑

- 本轮是 `SIM_DPI` 参数契约核对，不是 Windows 真实 DPI 切换或前台点击取证。
- 应用未传 `Columns` 时由 Core 按快照全部列冻结；显示排序变化不会改写已冻结的 `Order`。
- Codex 接线时应继续从 `snap.raw` 与 `view.Order` 构造请求，不传显示文本、缩放比例或浮点重建值。
- DevTools 参考：R03 `internal/ui/components/datagrid_filter.go` 的 `VisibleDataIndices` 保持原始行与可见行分离；R05 `internal/modules/sql_query/query_timeout.go` 的 `beginTabRun`/`releaseTimedOutRun` 保持任务归属。两者均未修改。
