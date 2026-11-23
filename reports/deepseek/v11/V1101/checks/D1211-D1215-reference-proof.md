# Win32 HWND 虚拟 UIA 片段参考

用于核对 V1101 的平台前提。这个独立程序创建一个窗口、一处原生 EDIT 以及一个 UIA 虚拟按钮。窗口根和虚拟子片段提供各自的 COM 接口。根返回 HWND host provider，子片段归属同一自定义 FragmentRoot。

## 已验证

| 服务端 | 外部客户端 | 从根枚举 | 虚拟节点 |
| --- | --- | --- | --- |
| x64 | Windows PowerShell / .NET UIAutomationClient | 原生 Pane + 虚拟 Button | HWND=0，RuntimeID 可读，RawViewWalker 可返回父根 |
| x86 | Windows PowerShell / .NET UIAutomationClient | 原生 Pane + 虚拟 Button | HWND=0，RuntimeID 可读，RawViewWalker 可返回父根 |

两次测试的客户端与服务器进程 ID 均不同，窗口均正常退出。此样例覆盖同机的跨进程枚举与父子关系。OpsTool Go 版本、Invoke、读屏和 Win7 实机仍需分别验证。 [Microsoft HWND 片段示例索引](https://learn.microsoft.com/en-us/windows/win32/winauto/samples-entry)

## 复跑

在 Visual Studio 的 x64 或 x86 开发人员命令提示符中，切到本目录并编译对应架构。

```cmd
cl /nologo /EHsc /std:c++17 /W4 /DUNICODE /D_UNICODE hwnd-fragment.cpp /Fe:hwnd-fragment.exe /link /SUBSYSTEM:WINDOWS user32.lib ole32.lib oleaut32.lib uiautomationcore.lib
powershell.exe -NoProfile -File check-hwnd-fragment.ps1 -Exe .\hwnd-fragment.exe
```

客户端按进程验证 HWND，从 `AutomationElement.FromHandle` 执行 `FindAll(Descendants)`，再通过 RawViewWalker 校验虚拟子节点及其父节点。
