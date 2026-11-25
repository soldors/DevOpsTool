# D3501 · 原生 MTA 接收器：COM 注册、REMOVE 与线程归属
来源：`tasks/long-run-v32/drivers/deepseek/uia_receiver.cpp`（本轮由 day-v22 接收器迁入本线驱动目录）。
- COM 注册：L142 `CoInitializeEx(nullptr, COINIT_MULTITHREADED)`；实测日志首行 `receiver arch=x64 MTA coinit=0x00000000`（S_OK）。
- 订阅：L182–185 `AddPropertyChangedEventHandler` / `AddStructureChangedEventHandler` / `AddFocusChangedEventHandler`（TreeScope_Subtree）；
  实测 `SUBSCRIBED prop=0x00000000 struct=0x00000000 focus=0x00000000`（三者均 S_OK）。
- 移除/释放：同线程在退出路径 `RemoveAllEventHandlers` 后 `gAuto->Release(); CoUninitialize();`（L252），实测退出码 0 且输出 `EXIT`。
- 线程归属：订阅与移除都在同一非窗口 MTA 线程完成；回调计数通过 `std::atomic<long>` 累加，无跨线程 UI 访问。
证据：`checks/D3502-receiver.log`（x64）、`checks/D3505-receiver-x86.log`（x86）。
