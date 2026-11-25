# D3486 · 授权 PG 回环 UI 全链路（会话/结果/历史 ID）— PARTIAL(LOOPBACK)
尝试：`go test -tags live ./cmd/opstool -run TestLiveWorkbenchPostgreSQL`（OPSTOOL_PG_LIVE=1）
结果：失败于夹具前置——该用例要求显式 `OPSTOOL_PG_HOST/PORT/DB/USER/PASS` 环境变量，本会话未注入（"端口必须是 1–65535 之间的整数"）。
已证：Core 侧授权回环 CSV/一致性用例通过（见 D3489-loopback-csv.log，`TestLiveLoopbackCSVConsistency`、`TestLiveLoopbackPing` pass）。
缺项：UI 工作台在回环上的 SQL 会话→结果→历史 ID 串联。
复跑：注入 OPSTOOL_PG_* 五个变量后运行上述目录，记录 session/runID/历史 time+title。
<!-- group8 unification -->
