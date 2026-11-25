# D3544 · 读取者超时只清本次实例并归档退出诊断 — PASS(模型层+实测)
- 接收器侧：有界等待（ready 后最多 5s 收集），随后同线程 Remove 三个 handler、Release、CoUninitialize 并输出 `EXIT`；
  实测退出码 0（D3502/D3505）；错误 PID 时退出码 4 且仅打印诊断（D3504）→ 只影响本次实例。
- 产品侧：`TestV32UIACloseDuringInvokeBounded`（D3520）关闭与 Invoke 并发 5 轮后 provider 归零、GDI 回基线。
- 诊断归档：`checks/D3502-receiver.log`、`D3504-negative.log`、`D3505-receiver-x86.log`。
缺项：真实读取者超时（前台长时间阻塞）未在独占桌面复现。
<!-- reopen 3541 -->
