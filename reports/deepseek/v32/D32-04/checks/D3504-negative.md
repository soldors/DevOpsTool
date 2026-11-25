# D3504 · 未订阅/错误 PID 对照：明确“没有真正接收”的诊断
- 以错误 PID（fixture pid+5000）运行接收器：`receiver arch=x64 MTA coinit=0x00000000` → `FAIL fixture window not found`，退出码 4。
- 未发生任何 PROP/STRUCT 事件，也未输出 SUBSCRIBED 成功行，诊断明确区分“找不到目标”与“订阅成功但无事件”。
证据：`checks/D3504-negative.log`。
