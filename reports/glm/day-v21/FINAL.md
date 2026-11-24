# day-v21 · GLM · FINAL

## 本线与基线

- Agent：GLM / ZCode；分支 `day-v21-glm`；工作树 `D:\Codes\DevOpsTool\.cache\day-v21\glm-modules`。
- 源码起 SHA：`day-v21-follow-up-base` = `92e2415`（day-v20 审回归合入后）。
- 环境：Windows 11 build 26300 x64、Go go1.26.1、fxtest/嵌入式回环、PostMessage 真机驱动（PID/HWND 归属验证）；共享桌面默认不操作前台输入。

## 各项结果（10/10 READY：9 PASS + 1 PARTIAL）

| ID | 任务 | 结果 | 检查点 SHA | 证据 |
| --- | --- | --- | --- | --- |
| G1 | 补 G6 并交付可复用隔离驱动 | **PASS** | `6d87686` | checks/G1-driver.log + 驱动脚本 |
| G2 | 慢 API+SSH+挂起 SFTP 同窗关停 | **PASS** | `91f0c4b` | checks/G2-{driver.log,fixture.log,04 png} |
| G3 | 真实 SFTP 同路径竞争 | **PASS** | `c624a2c` | checks/G3-run.log |
| G4 | 同名 API 请求独立编辑/保存/重开 | **PASS** | `819298e` | checks/G4-{driver.log,api.json,fixture.log} |
| G5 | SFTP 原生交互回焦与收尾 | **PARTIAL** | `37ededc` | checks/G5-driver.log |
| G6 | 损坏 SSH 配置与健康模块共存 | **PASS** | `015153f` | checks/G6-run.log |
| G7 | 终态审计崩溃与重开一致性 | **PASS** | `8799346` | checks/G7-run.log |
| G8 | API 失败恢复后的页面提示 | **PASS** | `7cf66e8` | checks/G8-run.log |
| G9 | SFTP 传输中断、重连与重试 | **PASS** | `3cebf4a` | checks/G9-run.log |
| G10 | 非 SQL 紧凑页面与键盘走查 | **PASS** | `60d1e96` | checks/G10-run.log |

机检：`check-follow-up.ps1 -Queue day-v21 -Agent GLM -Task G1..G10` 全 READY。

## 主任务真机成果

1. **G1 可复用隔离驱动**：四级检查（可见/PID/owner 根/挂起）+ 双独立进程同名对话框五场景（A 接受/B 错 PID 拒绝/C 错 owner 拒绝/D 超时/E 不可见安全退出）——拒绝分支**零输入断言**（inputCount=0）、清理仅限已启动测试 PID。day-v20 G6 缺口由此补齐。
2. **G2 同窗三模块**：慢 API（started=1/完成 0——取消传播实证）+ SSH 会话（归零）+ SFTP 挂起（对话框驱动后子系统 2）同进程并存 → WM_CLOSE 336ms 退出码 0 → 重开正常。
3. **G3 同路径竞争**：未授权拒绝保护 / CreateFileW 独占占用 → `写入目标文件失败，原文件未改动`（no-replace）/ 解锁重试成功 / 零残留。
4. **G4 同名禁令发现**：apicfg 拒绝同名请求（G515 唯一名契约扩展）——双请求以不同名种子独立键盘编辑（中文/转义）落盘 + 回环 2 条 + 冷重开回读。

## PARTIAL 口径与补测条件

- **G5 回焦**：Enter 重开对话框本轮未复现（day-v20 G1 已取证成功——flaky）。补测：独占桌面复跑 G5-driver-script.ps1 回焦段；或注入层焦点链回归（G10 覆盖）。

## 共享问题（Codex）

- 无共享 diff。fxtest 逐字节中断钩子扩展建议（G9 口径）交 Codex 评估。

## 待实机条件

Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实 IME、读屏器（沿用口径）；真键盘 Tab 走查（G10 为注入命中口径）。

## 命令与退出码

- `go build ./...` 0；`go vet ./cmd/opstool/` 0；`gofmt -l`（本线文件）空
- `go test ./...` → 15 包 ok，0 失败
