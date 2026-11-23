# OpsTool v10 联合评审 · 2026-11-23

本轮以 `03625d9` 为任务基线，产品代码起于 `0d3570f`。DeepSeek `752a1fe` 与 GLM `5ecc136` 在 `5e0bd7d` 合入隔离联调工作树。本地交付使用联调后的代码及重新构建的产物。原 Agent 分支和封包标签保留。

## 台账与收件

| 任务包 | 起止 SHA | 收件 |
| --- | --- | --- |
| V1001 | 03625d9 → d6a743a | 42 PASS，8 PARTIAL |
| V1003 | d6a743a → d9f11fd | 46 PASS，4 PARTIAL |
| V1005 | d9f11fd → ec17464 | 42 PASS，8 PARTIAL |
| V1007 | ec17464 → cf8290a | 42 PASS，8 PARTIAL |
| V1009 | cf8290a → 752a1fe | 36 PASS，14 PARTIAL |
| V1002 | 03625d9 → 89645aa | 50 行，1 个证据 SHA，缺证据分层和路径格式 |
| V1004 | 89645aa → aa1b55f | 50 行，2 个证据 SHA，缺证据分层和路径格式 |
| V1006 | 61c6b27 → 61c6b27 | 起止相同，未接续 V1004，50 个编号有误 |
| V1008 | 61c6b27 → 4d8442f | 80 行，有重复编号，1 个证据 SHA |
| V1010 | 4d8442f → 5ecc136 | 50 行，1 个证据 SHA，G1179 的 PASS 行写明需要前台 |

DeepSeek 五包结构通过，合计 208 PASS、42 PARTIAL。GLM 五包均被收件脚本归为 `REVIEW_GAP`，其 250 PASS 汇总无法通过逐轮证据确认。全线 `status.ps1 -RequireComplete` 出口码为 1。原始报告里的分级、SHA 和封包标签保留。联审仅整理了 DeepSeek 证据文件的换行空白。

## 代码联调

- 合入 GLM 的 20 个定向用例。修正 API Demo 异步回放，使回调由测试线程顺序消费。资产持久化用例从磁盘重开存储，SFTP 用例进入子系统后再取消，验证旧任务归属、取消调用和临时目录行为。Demo 回放、回环协议和前台操作分开验收。
- v10 实验 UIA 使用 `-uia-experimental` 开关，窗口根只处理有符号的 `UiaRootObjectId`。系统继续处理 MSAA 对象请求。根 provider 可读名称、窗口类型和帮助文本，COM 引用按窗口及客户端生命周期释放。实际客户端已读取关闭与开启状态，x64、x86 各通过两种状态。仍待完成应用自绘子节点遍历、Invoke、真实读屏及 Win7 SP1 上的实验验证。 [Microsoft WM_GETOBJECT](https://learn.microsoft.com/en-us/windows/win32/winauto/handling-the-wm-getobject-message) · [Microsoft UiaReturnRawElementProvider](https://learn.microsoft.com/en-us/windows/desktop/api/UIAutomationCoreApi/nf-uiautomationcoreapi-uiareturnrawelementprovider)
- UIA 客户端复验使用 Windows PowerShell 和 .NET `UIAutomationClient`，通过另一个进程的 HWND 查询。 [复验脚本](check-uia-root.ps1)

## 联调验收

| 检查 | 范围 |
| --- | --- |
| Go 全量测试 | x64、x86 各 16 个有测试的包 |
| Go 静态检查 | 默认及 live 标签 |
| PostgreSQL 真库 | 本机 PostgreSQL 16 回环 7 项，含目录、分页、宽表、取消重跑、CSV、只读和写入拒绝 |
| HTTP / SSH / SFTP | 既有 HTTP/TLS 与双 SSH/SFTP 回环，应用路径的注入与回归 |
| 桌面 | GDI/D2D 冒烟，浅深画面重绘探针、键盘链和模拟 DPI |
| 构建 | 标准 x64/x86、Win7 补丁 Go 候选 x64/x86，四个候选均在本机 Win11 做 GDI 冒烟 |

目标 Win7 SP1、独立 Win10、真实缩放/RDP/跨屏、中文 IME 实输、读屏、系统剪贴板与原生另存为仍需指定环境实测。使用合成数据的同机协议回环与授权外部主机验收分别记录。候选包和 SHA256 清单在工作区 `dist/long-run-v10`。
