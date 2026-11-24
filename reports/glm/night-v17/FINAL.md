# night-v17 · GLM · FINAL（收尾重验收版）

## 本线与基线

- Agent：GLM / ZCode；分支 `night-v17-glm`；工作树 `D:\Codes\DevOpsTool\.cache\night-v17\glm-modules`。
- 源码起 SHA：`night-v17-follow-up-base` = `9af2a42`。
- 原交付 `2eeeb83` 的检查点未按任务验收（测试文件不在所有权命名、RESULT.md 缺机器字段）。本轮按队列口径收尾：测试文件重命名为 `cmd/opstool/ui_v17_modules_followup_windows_test.go`（所有权命名，提交 `a42fccb`），逐项真实路径验收并独立提交。
- 环境：Windows 11 专业版 build 26300（host DPI≈150%），Go go1.26.1；真实回环夹具（httptest / fxtest SSH 服务器 ×2 / 隔离 TempDir）。无独立前台授权窗口、无 Win7/Win10 目标机。

## 各项结果（10/10 READY，全部 PASS；每项独立提交 + 机检 READY）

| ID | 任务 | 结果 | 检查点 SHA | 证据（`reports/glm/night-v17/<ID>/`） | 层级 |
| --- | --- | --- | --- | --- | --- |
| G1 | API 环境变量预览与缺项门禁 | **PASS** | `43ffa5e` | checks/G1-run.log | LOOPBACK |
| G2 | SSH 双会话指纹确认归属 | **PASS** | `84048bd` | checks/G2-run.log | LOOPBACK |
| G3 | SFTP 双传输进度与单项取消 | **PASS** | `b141e7e` | checks/G3-run.log | LOOPBACK |
| G4 | 生产资产 TLS 与只读状态联动 | **PASS** | `0b21b8a` | checks/G4-run.log | LOOPBACK |
| G5 | 审计存储故障与界面恢复 | **PASS** | `5e9888e` | checks/G5-run.log | LOCAL |
| G6 | API 方法切换与正文草稿边界 | **PASS** | `8a93014` | checks/G6-run.log | LOOPBACK |
| G7 | SSH 终端文本显示与内容隔离 | **PASS** | `620452a` | checks/G7-run.log | LOOPBACK |
| G8 | 资产分类筛选和详情回焦 | **PASS** | `f5b562b` | checks/G8-run.log | INJECT |
| G9 | 追踪耗时阈值和缺省值 | **PASS** | `10fe02a` | checks/G9-run.log | INJECT |
| G10 | API 环境旧数据的秘密迁移与回滚 | **PASS** | `36ffb1a` | checks/G10-run.log | LOCAL |

机检：`check-follow-up.ps1 -Queue night-v17 -Agent GLM -Task G1..G10` 全部 `READY · Status: PASS`。

## 相对原交付的真实增量（本线新增回归，无产品源码改动）

- **G1**：真实回环（httptest）验证缺项门控零收包（freeze ErrInvalid → 零出站）与补齐后正常入口收包次序。
- **G2**：双 fxtest 回环主机真实指纹（SHA256 摘要读回）、确认前认证次数 0（AuthAttempts）、拒绝/接受终态、RotateKey 真实换钥变更阻断且存储不更新。
- **G3**：真实回环双传输 ID 独立、阶段事件 [running succeeded]、单项取消零临时文件残留、成功文件 SHA256 读回一致。
- **G4**：字段校验文案 + 关闭端口回环连接测试错误类别（用户可见 `连接失败 · …`，服务层脱敏）。发现并记录 headless 窗口 hwnd=0 会丢弃 postToUI 回调的测试口径（live 桥测试需 hwnd=1，与 D60/D63 夹具一致）。
- **G5**：真实文件系统故障周期——占用路径、history.jsonl 只读阻断重开（ErrStorage 人可读）、恢复后前次记录不丢、事件计数精确不重复。
- **G6**：切回草稿后真实发送，回环体长（38 字节）与 SHA256 逐字节一致。
- **G7**：真实回环双会话交替输入零串线、UTF-8 无乱码、CSI 序列展示层剥离、审计零终端内容。
- **G8**：真实资产库筛选作用域（env/host 搜索）、详情身份、编辑落盘回环、store 重名拒绝（G515）与 UI 去歧义分层记录。
- **G9**：真实本地审计 7 条种子（99/100/101/500/501ms 边界 + 零耗时）阈值/搜索/排序/缺省值 + 明暗主题与详情两种前台状态。
- **G10**：手写 v1 旧配置迁移全周期——失败回滚字节级原样、恢复迁移引用 `apivar:e1:token`、磁盘明文移除、公开变量与匿名请求不变。证据不含秘密原文。

## 共享入口建议（Codex）

- **无需共享 diff**：本轮仅新增/修改本线所有文件（ui_v17_modules_followup_windows_test.go + reports/glm/night-v17/**）。G4 的 hwnd 口径为测试夹具注意点，非产品接线。

## 前台/目标机缺项（不阻塞本表 PASS；引用既有记录）

1. 交互桌面：原生 GetSaveFileName 另存为前台操作、URL 鼠标点击定位光标（night-v14 G1/G2 既有记录）。
2. 目标设备：Win7 SP1 x64/x86 实跑、Win10、RDP、真实 125%/150% DPI、IME 实输、读屏器（DeepSeek night-v17 FINAL 待实机项同口径）。

## 命令与退出码

- `go test ./...` → 0（15 包 ok，0 失败）
- `go test ./cmd/opstool/ -run 'TestNV17' -v` → 0（10/10 PASS）
- `go vet ./cmd/opstool/` → 0；`gofmt -l`（本线文件）→ 空
