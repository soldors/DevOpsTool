# D3493 · 复用 Core PG/CSV 测试与跨线服务口径
本轮已复用（LOOPBACK，需 OPSTOOL_PG_LIVE=1 与 -tags live）：
- `TestLiveLoopbackPing` / `TestLiveLoopbackCSVConsistency`（internal/adapters/postgres）→ pass，见 D3489-loopback-csv.log。
跨线口径：
- 结果排序/筛选语义与 CSV 写入规则归 Core（`internal/core/result`、`internal/core/export`）；UI 只按可见顺序取行并调用其写入契约。
- 本包导出读回（D3476/D3477/D3470）与 Core CSV 一致性用例结论一致：BOM+CRLF、\t 连接原值、NULL 与空串可区分、高精度不 float 化。
缺项：UI 工作台在回环上的会话/结果/历史串联仍需 OPSTOOL_PG_* 环境（D3486）。
