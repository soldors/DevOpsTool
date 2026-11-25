# D3581 · 资源树浏览→只读 SQL 执行（runID/回环结果）— PARTIAL
- 已证（INJECT）：`TestV32E2EBrowseThenRun` — 浏览 analytics-prod 不改变执行目标 orders-prod；执行产生 runID 并达终态；历史追加一条。
- 缺项：真实回环结果（需 `OPSTOOL_PG_HOST/PORT/DB/USER/PASS`）；Core 回环 CSV 一致性用例已 pass（D3489）。
复跑：注入 PG 环境→`-tags live ./cmd/opstool -run TestLiveWorkbenchPostgreSQL`→核对 session/runID/结果行数。
<!-- handoff 3581 -->
