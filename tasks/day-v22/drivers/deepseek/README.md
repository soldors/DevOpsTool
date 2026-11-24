# day-v22 UIA 原生接收夹具

`uia_fixture.cpp` 创建离屏的测试窗口，通过按 PID 命名的事件等待接收器完成订阅。接收器必须同时匹配调用者给出的测试 PID 与窗口类名。

使用 VS 开发者命令提示符。x64、x86 各在独立输出目录构建。

```cmd
cl /nologo /EHsc /std:c++17 /DUNICODE /D_UNICODE uia_fixture.cpp user32.lib ole32.lib oleaut32.lib uiautomationcore.lib /link /SUBSYSTEM:CONSOLE /ENTRY:wWinMainCRTStartup
cl /nologo /EHsc /std:c++17 /DUNICODE /D_UNICODE uia_receiver.cpp user32.lib ole32.lib oleaut32.lib uiautomationcore.lib
```

启动 `uia_fixture.exe` 后读取它的 PID，立即运行 `uia_receiver.exe OpsToolDay22UiaFixture <测试PID>`。用 `SUBSCRIBED`、`GO_ACK` 和客户端 `COUNTS` 核对链路，保留两个进程的退出码。

测试 OpsTool 时先启动本次专用的 Demo 进程并加 `-uia-experimental`，运行 `uia_receiver.exe OpsToolWorkbench <本次DemoPID> --invoke`。接收器会调用该测试进程的“执行查询”按钮。属性和结构订阅绑定目标树，焦点按目标进程筛选。首轮证据包含回调总数和有界退出。读屏及真实焦点迁移另行取证。
