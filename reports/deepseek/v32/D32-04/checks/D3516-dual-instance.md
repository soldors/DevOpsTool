# D3516 · 双实例隔离（真实外部接收器）
- 同时启动两个同类别参考窗口：fixture A pid=41748、fixture B pid=47012。
- 接收器绑定 **B** 运行：`fixture hwnd=0x6208C6 pid=47012`，`COUNTS prop=2 struct=3 focus=0`，`NONZERO=1`，退出码 0。
- 证据显示所有事件源 pid 均为绑定目标（47012），A 的事件未被接收 → 按 PID 与来源窗隔离成立。
- 对应 provider 层：`TestV32UIADualInstanceIsolation`（双实例缓存独立、A 关闭不影响 B）。
日志：`checks/D3516-receiverB.log`、`checks/D3516-fixA.log`、`checks/D3516-fixB.log`。
