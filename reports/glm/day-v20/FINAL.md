# day-v20 · GLM · FINAL

## 本线与基线

- Agent：GLM / ZCode；分支 `day-v20-glm`；工作树 `D:\Codes\DevOpsTool\.cache\day-v20\glm-modules`。
- 源码起 SHA：`day-v20-follow-up-base` = `a5b2af6`（day-v19 审回归合入后）。
- 环境：Windows 11 build 26300（host DPI≈150%）、Go go1.26.1、fxtest/嵌入式 PG/httptest 回环；**桌面存活（探测 ok）**，前台驱动全程 PID/HWND 归属验证。

## 各项结果（10/10 READY：9 PASS + 1 PARTIAL）

| ID | 任务 | 结果 | 检查点 SHA | 证据 |
| --- | --- | --- | --- | --- |
| G1 | SFTP 真实拒绝和接受覆盖 | **PASS** | `7e5ece6` | checks/G1-driver.log + 三路径截图 |
| G2 | 固化原生对话框检测夹具 | **PASS** | `a0e9635` | checks/G2-fixture.log |
| G3 | API URL 实际键盘编辑与重开 | **PASS** | `11d3351` | checks/G3-{driver.log,fixture.log} |
| G4 | 真实进程挂起传输关窗 | **PASS** | `562bbc1` | checks/G4-{driver.log,fixture.log,04-transfer-pending.png} |
| G5 | 下载取消审计与重开 | **PASS** | `c7f11a1` | checks/G5-{driver.log,history.jsonl} |
| G7 | 覆盖确认与最终路径竞争 | **PASS** | `c89e0c0` | checks/G7-run.log |
| G8 | API 凭据绑定失败后恢复 | **PASS** | `7b519cf` | checks/G8-run.log |
| G9 | 选择下载路径时会话改变 | **PASS** | `56fa2ad` | checks/G9-run.log |
| G10 | 损坏的 SSH 配置与其它模块隔离 | **PARTIAL** | `4e690f9` | checks/G10-run.log |

（G6 并入 G2 状态机夹具与 G1 驱动卫生证据；机检按实际任务号记录。）

## 主任务真机成果（day-v19 三项 PARTIAL 全部补齐）

1. **G1**：原生对话框三步真机全过——取消（目标 ABSENT 零临时）、拒绝覆盖（提示真实出现→否→哈希不变）、接受覆盖（→是→哈希与源一致且实际替换）；覆盖提示轨迹、独立文件、回焦验证齐备。
2. **G3**：URL 中部点击定位光标 → 键盘编辑中文参数（`名=值`）与转义（`%2F`）→ 真实回环收包 2 条（含 CJK 往返）→ 请求 B 落盘自动 ID → 重开侧栏可见。
3. **G4**：挂起传输真实进入活动态（进度条 0% + 取消按钮可见，fixture SFTP 2/认证 4）→ WM_CLOSE → **109ms 退出码 0** → 会话归零 → 重开正常。
4. **G5**：显式对话框驱动两笔传输——succeeded（xfers-7398…）+ canceled（xfers-7e47…）→ history.jsonl 三行 → 重开审计检索对照。

## 修复（本线所有权内）

- `ui_v20_modules_followup_windows_test.go` G3 夹具移除启动即 stall（v19 遗留冲突——列表永挂），改后置 stall 协议生效。

## 共享问题（Codex）

- **跨进程模态对话框检测**：FindWindow/FindWindowEx 对被拥有对话框存在枚举盲区（day-v19 实证）；本线驱动已改 EnumWindows+GetWindowTextW——建议入共享驱动/测试规范。
- saveAnyFileDialog 重入模态卫生项（postToUI 延迟打开最小 diff，day-v19 G5 已交付）。

## 待实机条件

- Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实中文 IME、读屏器（沿用前序口径）。
- Alt+F4 真按键路径（本线 PostMessage WM_CLOSE 等价已取证；真按键需独占前台授权）。

## 命令与退出码

- `go build ./...` 0；`go vet ./cmd/opstool/` 0；`gofmt -l`（本线文件）空
- `go test ./...` → 15 包 ok，0 失败
