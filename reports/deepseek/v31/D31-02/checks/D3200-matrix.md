# D3200 正常快捷键与实机 IME 证据矩阵
| 项 | 层级 | 证据 | 结论 |
| F5 执行当前语句 | INJECT | D3191 TestV31F5KeepsTarget | PASS |
| Ctrl+Enter 正/反向选区 | INJECT | D3192 TestV31CtrlEnterReverseSel | PASS |
| 失败保留视图 | INJECT | D3193 TestV31FailKeepsView | PASS |
| 取消切标签归属 | INJECT | D3194 TestV31CancelSwitchAttribution | PASS |
| 组合状态机(提交/取消/去重/代理对) | INJECT | D3171-3180 | PASS |
| 真实中文输入/候选锚点/Ctrl+Enter实体键 | LOCAL | 需专用前台+微软拼音 | PARTIAL(D3181-3189) |
| 异DPI候选锚点 | TARGET | 需异DPI屏 | PARTIAL(D3187) |
结论: 快捷键与组合状态机注入层全覆盖 PASS; 真实 IME/实体键/异DPI 待专用环境。
