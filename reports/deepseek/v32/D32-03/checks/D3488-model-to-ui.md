# D3488 · 从模型到正常 UI 操作的可复跑证据
| 阶段 | 模型/注入证据 | UI 正常入口证据 |
| 结果换代 | D3456 stale 动作拒绝 | D3460 新结果到达后详情不指向越界行 |
| 原值 | D3461/NULL/精度 | D3462 多行制表；D3463 失败重试 |
| 导出 | D3466–D3470 冻结/回焦/读回 | D3476–D3480 BOM/公式/ID/字节 |
| 历史 | D3481–D3484 | D3485 入口命中 |
复跑：`go test ./cmd/opstool/ -run 'TestV32(Press|Filter|TwoTabs|ResultFocus|Detail|Original|Multiline|Clipboard|Interleaved|CSV|Export|History)' -json -count=1`
