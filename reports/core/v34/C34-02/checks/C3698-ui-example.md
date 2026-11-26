# C3698 · UI 消费示例（交给 DeepSeek）
```go
// 订阅执行事件，按阶段渲染状态条；终态用投影字段做摘要，不读 Snapshot.SQL。
events.Subscribe(func(ev core.Event) {
    if ev.Kind != core.EventRun || ev.ID != currentRunID { return }
    if d, ok := ev.Payload.(*exec.Diagnostic); ok {
        stage = string(d.Stage)
        rowsRead = d.RowsRead
    }
    switch core.RunState(ev.State) {
    case core.RunSucceeded: status = "成功"
    case core.RunCanceled:  status = "已取消"
    case core.RunTimedOut:  status = "超时"
    case core.RunFailed:    status = diagnosticText(ev.Err.Kind)
    }
})
```
说明：UI 现有 `runEvent` 适配层已消费同一字段集；`Retry` 需显式调用 `service.Retry(ctx, prevRunID, req)`。


