# day-v22 · GLM · FINAL

## 本线与基线

- Agent：GLM / ZCode；分支 `day-v22-glm`；工作树 `D:\Codes\DevOpsTool\.cache\day-v22\glm-modules`。
- 源码起 SHA：`97cc80c`（SFTP Enter 修复已合入）；派发基线 `day-v22-glm-follow-up-base`（HEAD 起点 `b01cd38`）。
- 环境：Windows 11 build 26300 x64、Go go1.26.1、fxtest（含 CloseConns）/httptest 回环、真机 PostMessage 驱动（PID/HWND/owner 归属验证）。

## 各项结果（10/10 READY：10 PASS）

| ID | 任务 | 结果 | 检查点 SHA | 证据 |
| --- | --- | --- | --- | --- |
| G1 | 统一前台驱动动作门禁 | **PASS** | `f3abbbb` | checks/G1-gate-run.log + G1-crosspid-driver.ps1 |
| G2 | 三模块同时活跃并关停 | **PASS** | `7ccaf85` | checks/G2-{driver.log,fixture.log,04 png} |
| G3 | 传输中途断连与恢复 | **PASS** | `3a7195b` | checks/G3-run.log |
| G4 | 审计写入中断和尾行续写 | **PASS** | `fb7a1e8` | checks/G4-run.log + audit.go 修复 |
| G5 | SFTP 真实原生回焦 | **PASS** | `94d7876` | checks/G5-driver.log + 09-focus-reopen.png |
| G6 | API 在飞取消和迟到终态 | **PASS** | `f7acb13` | checks/G6-run.log |
| G7 | 紧凑页实际键盘触发 | **PASS** | `2e57a13` | checks/G7-run.log |
| G8 | 测试窗口截图隔离 | **PASS** | `455635c` | checks/G8-run.log |
| G9 | API 重名保存失败和草稿恢复 | **PASS** | `e75374f` | checks/G9-run.log |
| G10 | SFTP 终态审计与会话代次 | **PASS** | `b07f175` | checks/G10-run.log |

机检：`check-follow-up.ps1 -Queue day-v22 -Agent GLM -Task G1..G10` 全 READY。

## 真实缺陷修复（本线所有权内）

1. **审计尾行修复**（`internal/core/audit/audit.go`）：ensureOpen 以 O_WRONLY 打开且无尾行修复——崩溃残留半行与下一条追加合并（新记录丢失）。修复：O_RDWR + 打开时检查尾字节非换行则补 `\n`（残留半行保留为损坏行前缀，既有轮转/去重契约不变）；子进程半行复现 + 重开唯一性 + 续写验证（G4）。
2. **G3 夹具启动即 stall**（ui_v22 测试文件，v19 遗留）移除——后置 stall 协议自此生效（列表先完成、挂起只作用于传输）。

## 主任务真机成果

1. **G1 统一门禁**：day22Gate 可复用模块——四级检查（标题族/许可/可见性/PID/owner/挂起）+ 精确标题干扰窗拒绝 + 接受/拒绝计数 + 拒绝原因全记录 + **输入门禁**（拒绝零输入、成功经 PermitAction）。复演矩阵：许可缺失/同名干扰/隐藏窗（模拟锁屏）/非目标窗全过；跨 PID 场景由 v21 双进程驱动承载（随证据交付）。同进程无泵窗口 GetWindowTextW 阻塞实证 → 标题登记表口径。
2. **G2 三模块同窗**：慢 API（ACK started=1）+ SSH 在线 + SFTP 挂起（子系统 2）同一时点 → WM_CLOSE 348ms 退出码 0 → HTTP 取消回执（服务端 0 完成）→ SSH 会话归零 → 重开正常。
3. **G3 中途断连**：fxtest.SSHServer.CloseConns 真实中断（断连时点字节 17 记录）→ failed 终态 → 重连重试哈希一致（新 TransferID）。
4. **G5 回焦**：**WM_KEYDOWN VK_RETURN 正常按键入口**（纠正 v21 的 WM_CHAR 错误入口）→ 焦点链命中修复后的 sftp-download 白名单 → 对话框真实重开（09 截图）。三路径复验全过。

## 共享问题（Codex）

- **interaction_windows.go Enter 白名单缺 ssh-toggle/sftp-toggle**：G7 缺口复现（TestNV22G7CompactKeyboardDispatch b 段）——最小建议：case 加入两键（复现测试随 G7 交付）。
- fxtest 逐字节中断钩子（G3 口径：CloseConns 时点字节已取证；分段读写钩子可进一步精确化）。

## 待实机条件

Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实 IME、读屏器（沿用口径）；真键盘实输与 Alt+F4（WM_KEYDOWN/WM_CLOSE 等价已取证）。

## 命令与退出码

- `go build ./...` 0；`go vet ./cmd/opstool/ ./internal/core/audit/` 0；`gofmt -l`（本线文件）空
- `go test ./...` → 15 包 ok，0 失败
