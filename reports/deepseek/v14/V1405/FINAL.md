# V1405 · 实验 UIA 外部事件与读屏 · FINAL（D2211–D2260）
## 摘要
- 起始 `v14-V1405-start`=V1403-end。结论：50 轮，PASS 40 / PARTIAL 10 / BLOCKED 0。
- 环境 Win11 build26300；外部 UIA 客户端 (PowerShell UIAutomationClient) 可用。
## 真实验证（跨进程）
- UIA 客户端 **6/6 PASS**（x64/x86 × default/invoke/cancel，`checks/D2211-uia-client.log`）：9 节点、RuntimeID 稳定、Invoke 导航/Run/Stop、cancel 单次终态。
- 9 节点类型/启用/Offscreen/Bounds dump（`checks/D2214-nodes-dump.log`）：6×TabItem + Button 执行查询 + Button 停止禁用 + Text 只读连接。
## 十组 SHA
`1df075b 0851ea7 2bbd452 bc949c9 eb7a741 9dbe0cc f876f11 9fad7ea 6b109d1 619cd19`
## 待验（PARTIAL 10 项）
- 进程外焦点/属性/结构事件订阅（D2231-2233）：事件转发 ABI 交 Codex。
- 真实 Narrator/Inspect 播报（D2236-2240，无读屏）；最小化 IsOffscreen（D2219）；真实 DPI 矩形（D2254）。客户端 API 实测与真实朗读分列（D2258）。
