# day-v19 · GLM · FINAL

## 本线与基线

- Agent：GLM / ZCode；分支 `day-v19-glm`；工作树 `D:\Codes\DevOpsTool\.cache\day-v19\glm-modules`。
- 源码起 SHA：`day-v19-follow-up-base` = `18561fe`（day-v18 联审合入后）。
- 环境：Windows 11 build 26300（host DPI≈150%）、Go go1.26.1、fxtest/嵌入式 PG16/httptest 回环；**共享桌面（运行中段工作站锁定——G1 08C 截图捕获锁屏），按规则前台任务转回环/注入并如实 PARTIAL**。

## 各项结果（10/10 READY：7 PASS + 3 PARTIAL）

| ID | 任务 | 结果 | 检查点 SHA | 证据 |
| --- | --- | --- | --- | --- |
| G1 | SFTP 原生保存对话框三步 | **PARTIAL** | `030c4ef` | checks/G1-{driver.log,inject-run.log,app-instrument.err} |
| G2 | API 真实编辑到回环收包 | **PARTIAL** | `73c4e2f` | checks/G2-run.log |
| G3 | 真实进程关窗与挂起传输 | **PARTIAL** | `4d25b19` | checks/G3-run.log |
| G4 | live SSH 页面失败恢复 | **PASS** | `5ea28c0` | checks/G4-run.log |
| G5 | 收束 SFTP 默认路径异常 | **PASS** | `08fb5e3` | checks/G5-{probe.log,enumwindows.txt,findwindow-chain.txt,defer-suggestion.diff} |
| G6 | 前台夹具限定进程与清理 | **PASS** | `1a1f6c5` | checks/G6-{driver-hygiene.md,probe-cleanup.log} |
| G7 | 取消下载的审计关联与重开 | **PARTIAL** | `1b35603` | checks/G7-run.log |
| G8 | API 取消后跨标签迟到响应 | **PASS** | `51524a0` | checks/G8-run.log |
| G9 | SSH 桥初始化失败后恢复 | **PASS** | `7320c74` | checks/G9-run.log |
| G10 | 目录切换后同名文件下载 | **PASS** | `15bac90` | checks/G10-run.log |

机检：`check-follow-up.ps1 -Queue day-v19 -Agent GLM -Task G1..G10` 全 READY。

## G5 机制收束（本日最重要发现，详见 checks/G5-defer-suggestion.diff 与三份对照证据）

**day-v18"瞬间返回默认名"系三层叠加，已逐项收束**：
1. 原生另存为机制正常——裸进程探针与应用内仪器化均显示对话框打开并等待（无 UI 瞬回机制不存在）；
2. **FindWindow/FindWindowEx 枚举盲区**——跨进程被拥有模态对话框不可见（EnumWindows 同 PID 可见、FindWindow 链仅空条目，活体对照取证）；v18 驱动因此全部误判"未出现"；
3. v18 CWD 默认名文件 = 驱动自身后续 SendKeys(ENTER) 落在开着的对话框误触保存的真实下载产物（内容=当时源，逐字节核对成立）。

## 真实层实测亮点

- **G1**：真机连接/抽屉列举/下载入口命中后，**取消路径完整通过**（对话框真实打开 → BM_CLICK 取消 → 目标 ABSENT 零临时）+ **回焦验证**（Enter 重开对话框）；PID/HWND 归属验证全程记录。
- **G4**：live SSH 页（day-v18 接线产物）失败恢复——凭据失效 sshFailed + 3 行人可读反馈、首次信任取消阻断、恢复重试成功、信任落盘摘要。
- **G9**：SSH 桥初始化失败（坏信任文件）→ SSH 动作整体撤下 + 其它模块可用 → 重建配置重开恢复（day-v18 接线的门禁语义闭环）。
- **G8/G10**：跨标签迟到响应归属守卫、双目录同名下载归属——真实回环断言通过。

## PARTIAL 口径与补测条件

- **G1/G2/G3/G7**：前台步骤（对话框拒绝/接受覆盖、鼠标定位 URL 光标编辑、真实进程关窗、真实剪贴板复核）——工作站中段锁定截断。补测：独占授权桌面复跑本线驱动脚本（checks/ 内随证据交付，EnumWindows 检测已修复）。
- 引用基线：day-v18 真机证据（G1 连接/下载、G3 关窗退出码 0、G5 剪贴板读回）。

## 共享入口建议（Codex）

- saveAnyFileDialog 本体无需改动；可选卫生项：startDownload 对话框经 postToUI 延迟打开（最小 diff 见 checks/G5-defer-suggestion.diff，自检提交 01154b6 提取后按所有权程序回退）。
- 驱动/测试警示：跨进程模态对话框检测必须 EnumWindows+GetWindowTextW（FindWindow 盲区实证）。

## 命令与退出码

- `go build ./...` 0；`go vet ./cmd/opstool/` 0；`gofmt -l`（本线文件）空
- `go test ./...` → 15 包 ok，0 失败
