# day-v20 联审

集成起点 `c995aa4`。DeepSeek 提交 `34ba3d8`，GLM 提交 `9dbf390`。DeepSeek 10 项机检 READY，台账 6 PASS、4 PARTIAL。GLM 实查 9 项 READY，台账 8 PASS、1 PARTIAL。G6 无独立 RESULT.md 与检查点，合并引用 G1/G2 尚未达到该项收件标准。READY 代表提交结构与证据路径通过机检，实测范围见下。

## 原生界面和服务证据

| 项目 | 本次联审认可范围 | 未验证项 |
| --- | --- | --- |
| GLM G1 | 取消无目标，拒绝覆盖保原哈希，接受覆盖后目标与源哈希一致。日志最后统计两个文件，是两条覆盖路径的目标文件；取消时计数为零。 | 同轮日志写明 Enter 未重开，回焦收尾仍待验。 |
| GLM G2/G6 | Unicode 枚举可识别合成标题，窗口关闭后匹配为空。 | G2 夹具的两个窗体在同一进程，未独立验证同标题错 PID/owner、会话锁定及前台不操作。驱动与截图保留原分支。 |
| GLM G3 | 原生 URL 编辑、回环收到含中文与 %2F 参数的请求和第二条请求、配置落盘并重开。 | 同名不同 ID 的选择与归属另验。 |
| GLM G4 | SSH/SFTP 传输处于活动态后向测试窗口发 WM_CLOSE，109 ms 正常退出，回环活跃会话归零，重开可用。 | 夹具慢 API 开始计数为 0，同窗三路并发回收及实际 Alt+F4/顶栏点击待验。 |
| GLM G5 | 同一实际进程写出成功、取消两条不同 TransferID 的审计，重开检索。 | 原生步骤留原分支证据。 |
| GLM G7 | 注入确认后完成拒绝及接受覆盖的回环测试。 | “竞争”分支只重复一次下载，没改变或占用目标路径，无竞争部分的验收结论。 |

## 代码联审

- **UIA**。合入实验通知 ABI 与引用管理，保持默认关闭。联审修正 ChildRemoved 枚举值为 1、ChildAdded 从子 provider 发出并使用空 runtime ID 参数、ChildRemoved 从根发出并携带子 runtime ID，x64 的按值 VARIANT 临时副本做 16 字节对齐。发布新快照时释放已移除的缓存引用，外部持有者仍可独立释放。双架构调用返回成功是 ABI 层证据；D4 外部客户端接收仍是 PARTIAL。 [Win32 结构事件](https://learn.microsoft.com/en-us/windows/desktop/api/uiautomationcore/ne-uiautomationcore-structurechangetype) · [结构通知签名](https://learn.microsoft.com/en-us/windows/win32/api/uiautomationcoreapi/nf-uiautomationcoreapi-uiaraisestructurechangedevent) · [x64 调用约定](https://learn.microsoft.com/en-us/cpp/build/x64-calling-convention)
- **API 与 SFTP**。收录 G8 和 G9 的修订回归。G8 用正常发送入口和服务端计数验证两种无效绑定零出站、合法绑定一次成功。G9 在路径选择器回调中经断开入口改变会话，确认没有创建过期下载，重连后真实读回。G10 修正无 HWND 导致回投被丢弃的夹具缺口，扩展已有故障恢复用例，验证坏 SSH 配置下资产页仍可用及配置重建后窗口路径确实连接回环。完整资产与 API 持久化组合场景另验。
- **独立 Core 线**。D9 高精度结果比较移交 C1。此次收录显示精度及常用数值比较回归。Core 的生产提交等待独立交付后联审；本次产品代码的变化集中在实验 UIA。
- **收件边界**。保留两线现场驱动、截图和台账在原分支。原生保存入口沿用真实三路径已取证的实现。驱动涉及前台和模态窗口，G2/G6 覆盖缺口关闭后再纳入可复用夹具。

## 本地复验

x64 与 x86 的 Go 构建、常规及 live 静态检查、全量测试均通过。额外复验实验 UIA 声明与结构参数、provider 外部持有、G8 双零出站和 G9 断开回调，以及损坏 SSH 配置修复后的回环连接。原始前台轨迹按归档日志审阅。
