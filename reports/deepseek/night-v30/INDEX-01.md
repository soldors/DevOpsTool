# night-v30 DeepSeek · 批次索引 01（D1–D5）

工作树 `D:\Codes\DevOpsTool\.cache\night-v30\deepseek-ui` · 分支 `night-v30-deepseek` · 起 `e6ab5bb`。
每项独立提交 RESULT.md + 本项证据；check-follow-up 全 READY。

| ID | 行为 | 状态 | 检查点 SHA | 证据 |
| --- | --- | --- | --- | --- |
| D1 | SQL 结果焦点生命周期 | PASS | `bcc1286` | INJECT checks/D1-focusclamp.log（**修复** clampFocusIndex 焦点悬空） |
| D2 | 结果复制与历史详情归属 | PASS | `d9f9c79` | INJECT checks/D2-copyattrib.log |
| D3 | 长值/NULL/空串布局 | PASS | `888342a` | INJECT checks/D3-longvalue.log |
| D4 | 横向滚动表头与正文 | PASS | `f93386a` | INJECT checks/D4-hscroll-hit.log |
| D5 | SQL 连接与执行目标 | PASS | `8ccb680` | LOOPBACK checks/D5-loopback.log + INJECT checks/D5-dualtarget.log |

- 实际产品修复：D1（`chrome_windows.go clampFocusIndex`，重绘后焦点夹紧）。
- D2–D5 基线行为正确，交付定向回归。
- 回归：全 `cmd/opstool` 通过（D1 后 23.7s）。
