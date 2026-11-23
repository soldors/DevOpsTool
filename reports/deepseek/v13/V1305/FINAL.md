# V1305 · UIA 读屏、状态通知与窗口生命周期 · FINAL（D1811–D1860）

## 摘要
- 起始 `v13-V1305-start`=V1303-end。结论：50 轮，PASS 41 / PARTIAL 9 / BLOCKED 0。
- 环境 Win11 build26300；外部 UIA 客户端 (PowerShell UIAutomationClient) 可用。

## 真实验证（跨进程）
- UIA 客户端 x64 default/invoke/cancel **3/3 PASS**（`checks/D1811-uia-client.log`）：9 控件 root=OpsTool 工作台、RuntimeID 稳定、Bounds 有效、Invoke 导航、Run/Stop、cancel 40ms。
- 9 控件类型/状态 dump（`checks/D1814-nodes-dump.log`）：6×TabItem + Button 执行查询 + Button 停止禁用 + Text 只读连接。
- x86 invoke/cancel 在 harness 收尾时序 PARTIAL（x86 反复开关的 close 时序，非产品缺陷，直接 WM_CLOSE exit 0/39ms 已验）。

## 十组 SHA
`5184dc2 6c80a9d ddb430e d576b5b d9ca3a3 14838ee ed83c9d e8444e3 29fa66b 9baf0d9`

## 待验（PARTIAL 9 项）
- 真实 Narrator/Inspect 读屏（D1813/1836-1839）、x86 invoke/cancel harness 时序（D1832/1835/1843/1848）：无读屏环境 + x86 harness 收尾；产品 x64 全路径与 9 控件状态已 PASS，默认实验关、GDI 回退。
