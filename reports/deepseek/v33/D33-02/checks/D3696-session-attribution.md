# D3696 · 会话归属（接口与真实发送摘要）
| 项 | 接口 | 本轮证据 |
| 执行目标 | `session.assetID`（浏览 `session.browse` 独立） | D3656/D3658/D3659/D3660 |
| 运行归属 | `session.runID` + `app.runningSession` | D3681–D3685 |
| 结果归属 | `resultSnapshot.runID` + 会话视图 | v32 D3456/D3458，本包 D3670 |
| 历史归属 | `addHistoryFor(s,e)` 按会话 | D3655/D3684 |
摘要：真实发送文本 = `sqltext.Locate(text, sel)`；浏览上下文不参与发送（D3656 已断言）。
<!-- group10 -->
