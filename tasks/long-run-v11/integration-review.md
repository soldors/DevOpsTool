# OpsTool v11 联合评审 · 2026-11-23

任务基线 `db6949a`。DeepSeek `2207c3f`、GLM `2d1be36` 与阶段裁决 `9fa3753` 在 `f1ca4cc` 合入隔离联调工作树。原 Agent 分支和标签保留。

## 收件

| 包 | 起止 SHA | 实际核对 |
| --- | --- | --- |
| V1101 | db6949a → b4c4748 | 30 PASS / 20 PARTIAL |
| V1103 | b4c4748 → 24ec141 | 26 PASS / 24 PARTIAL |
| V1105 | 24ec141 → e805aa2 | 44 PASS / 6 PARTIAL |
| V1107 | e805aa2 → dfb0d59 | 45 PASS / 5 PARTIAL |
| V1109 | dfb0d59 → 2207c3f | 37 PASS / 13 PARTIAL |
| V1102 | db6949a → 8dd8b23 | 50 行，1 个证据 SHA，缺逐轮证据路径格式 |
| V1104 | 8dd8b23 → 2d1be36 | 50 行，1 个证据 SHA，缺逐轮证据路径格式 |
| V1106 | 2d1be36 → 2d1be36 | 50 行，起止相同，1 个证据 SHA |
| V1108 | 2d1be36 → 2d1be36 | 50 行，起止相同，1 个证据 SHA |
| V1110 | 2d1be36 → 2d1be36 | 50 行，起止相同，1 个证据 SHA |

DeepSeek 的原封包共 182 PASS、68 PARTIAL。GLM 全部五包的收件状态是 `REVIEW_GAP`，整体验收脚本对原交付退出 1，250 PASS 无法按证据确认。实际 GLM 代码差异为一个新增 API 测试文件，其他模块引用既有测试。联调保留原台账状态及标签，仅整理证据文件行尾。下面的联合实测单独统计。

## 主程序集成

- 实验性 UIA 扩展到 9 个自绘控件。窗口根和虚拟元素使用独立的 Simple、Fragment、FragmentRoot 和适用的 Invoke 接口。导航与按钮的边界采用实际 GDI 布局和客户区原点，虚拟节点用 UIA 追加 RuntimeID，并在离开视图或查询换代后退役。Scintilla 原生子窗留在系统路径。 [Microsoft 原生 provider 契约](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-serversideprovider)
- 外部客户端在 x64/x86 上通过 `AutomationElement.FromHandle` 读到虚拟子节点，核查了父根、坐标和 RuntimeID。Invoke 由原生 UI 线程执行既有导航、Run 与 Stop，执行前重校验当前窗、会话和运行 ID。Demo 实测已切进 API 再回 SQL，并运行、取消查询。默认关闭 `-uia-experimental`，两种架构均走原有默认路径。 [外部客户端复测](check-uia-fragments.ps1)
- 修正 GLM 新增 API 回归。回显请求使用主程序 Live 适配路径，对账方法、真实路径、重复参数顺序和请求体、请求头。Demo 回调由测试线程消费并核对请求归属。URL 鼠标定位及方向键、SFTP 另存为测试钩子、关窗取消入口在此前版本已接通，本次复核这些入口。
- 编译及运行均沿用项目的纯 Go Windows 构建。保留独立 C++ 平台参考供定位。实验读屏播报和真实交互焦点仍待目标环境验收。

## 联调验证

| 项目 | 覆盖 |
| --- | --- |
| Go 全量测试与静态检查 | x64 和 x86 全量测试，默认和 live 标签 vet |
| PostgreSQL 16 真库 | 7 项回环测试，覆盖目录、分页、宽表、取消重跑、CSV、只读和数据库写拒绝 |
| 外部 UIA | x64/x86 的 default、invoke、cancel 三种路径 |
| 桌面探针 | GDI/D2D、浅深串行重绘、六模块键盘及模拟 DPI |
| 标准版和 Win7 候选 | 各 x64/x86，四个包在当前 Win11 执行 GDI 冒烟 |

待实机包括 Win7 SP1、独立 Win10、真实缩放/多屏/RDP、真实中文 IME、Narrator/Inspect、系统剪贴板及原生另存为。真实外部主机与本机回环证据分列。候选包及 SHA256 清单在工作区 `dist/long-run-v11`。
