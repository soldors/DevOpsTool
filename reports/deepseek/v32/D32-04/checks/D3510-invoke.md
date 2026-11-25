# D3510 · UIA Invoke 执行 Run 与 Stop 并核对会话终态
- provider/动作层：`TestV32UIAInvokeRunStop` — Invoke Run 后 runningSession 绑定该会话并达 statusDone；再运行后 Invoke Stop 达取消/完成终态。
- 外部 Invoke 路径：接收器 `--invoke` 模式用于对工作台按钮发起 Invoke（CLI 见 D3550 复跑入口）；本机当前以前述动作层证据 + 外部枚举（D3507）为准。
- 缺项：外部 Invoke 的按钮定位与终态对照在独占前台会话复跑（命令已固化）。
