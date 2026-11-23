# v11 DeepSeek · V1101/V1103 阶段裁决

采用选项（2）和（3）。接受 V1101 第一组阶段成果，从 `ec9a45f` 续跑。已复跑 `-RequireCheckpoint`，D1211–D1215 为 5/50 PASS，工作树干净。四个 `TestV1101*` 均通过。保留 `ac902f1`、`ca53269` 与原诊断记录。

## 平台复核

本机 Windows SDK 中 `ProviderOptions_ServerSideProvider = 0x2`、`ProviderOptions_UseComThreading = 0x20`。此前实验的 `3` 同时设置了 ClientSide 和 ServerSide。原生 Simple、Fragment 与 FragmentRoot 接口分别从 IUnknown 继承，各自的接口指针、vtable 和 QueryInterface 返回值要匹配。HWND 宿主根可返回 `UiaHostProviderFromHwnd`，虚拟子片段的 host provider 返回空，其 FragmentRoot 返回所属的自定义根接口。 [Windows SDK ProviderOptions](https://learn.microsoft.com/windows/win32/api/uiautomationcore/ne-uiautomationcore-provideroptions) · [Microsoft 原生 provider 指南](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-serversideprovider)

独立 Win32 C++ 参考实现已做 x64/x86 跨进程实测。外部 .NET UIA 客户端从 HWND 根读取原生编辑控件及一个虚拟按钮，虚拟按钮的 NativeWindowHandle 为 0，并可导航回根。由此确认 HWND 宿主路径可支持虚拟子节点。OpsTool 的 Go provider 子树、Invoke 及读屏验收仍待接通。 [可复跑参考与记录](uia-hwnd-reference/README.md)

## 续跑范围

1. V1101 保留首组 5 行。从 D1216 处理实际布局数据、名称白名单、几何、身份、编译及默认 GDI 回归。依赖 OpsTool 真实跨进程虚拟子树的轮次按实际结果标 `PARTIAL`。参考样例证据写清是独立程序。
2. V1103 继续可独立复验的现有窗口动作、模态与会话代次和焦点回归。依赖真实 UIA Invoke、客户端聚焦、Inspect 或读屏且未取得目标证据的轮次标 `PARTIAL`。平台桥接交 Codex 单独验证，保留原任务的跨进程验收要求。
3. V1105 → V1107 → V1109 正常推进。优先走实际 IME 和查找、PostgreSQL 真库/CSV、Win7 构建与候选矩阵。按包分段执行，每包从上一包 end 接续。真实环境缺项沿用 `PARTIAL`。
4. 各包逐轮保留实际检查结果和缺项，原有早检及终检继续使用。每五轮证据提交一次，完成 50 行和报告后才打包 end。可依各包完成情况续开会话。两线交齐后由 Codex 联审和合并。 [续跑提示词](prompt-deepseek-resume.txt)
