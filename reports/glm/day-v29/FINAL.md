# day-v29 · GLM · FINAL（第一批 G1-G5）

## 本线与基线

- Agent：GLM / ZCode；分支 `day-v29-glm`；工作树 `D:\Codes\DevOpsTool\.cache\day-v29\glm-modules`。
- 源码起 SHA：`139753f`（day-v25 集成合入后）；派发基线 `day-v29-follow-up-base` = `179eb97`。
- 环境：Windows 11 build 26300 x64、Go go1.26.1、fxtest/httptest 回环、PostMessage 真机驱动。

## 第一批结果（G1-G5，5/5 READY：5 PASS）

| ID | 任务 | 结果 | 检查点 SHA | 证据 |
| --- | --- | --- | --- | --- |
| G1 | SFTP 截断从操作到落盘 | **PASS** | `65dbb49` | checks/G1-run.log |
| G2 | 另存为期间会话与路径归属 | **PASS** | `21c9a03` | checks/G2-run.log |
| G3 | 审计超限与 I/O 失败 | **PASS** | `d884659` | checks/G3-run.log |
| G4 | 受保护 API 取消后重试 | **PASS** | `4b1b9a4` | checks/G4-run.log |
| G5 | 三模块同窗关停及冷重开 | **PASS** | `9d43ed9` | checks/G5-run.log |

机检：`check-follow-up.ps1 -Queue day-v29 -Agent GLM -Task G1..G5` 全 READY。

## 亮点

1. **G1**：10MB 回环传输，等待 progress Bytes>0 后 CloseConns → 断连发生在传输途中；三终态审计 per TransferID 唯一。
2. **G2**：选址回调注入 gen 变化 → stillCurrent 守卫生效 → 传输不发起、目标不存在、零临时。
3. **G3**：>1.1MB 超限行不中止扫描；CreateFileW 独占句柄 → audit.Open 报错 → 解除后追加安全。
4. **G4**：真回环取消传播 + B 先完成 + 迟到守卫 + 显式重试 + 审计 RefID 唯一。
5. **G5**：三模块同时活跃 → cancelWindowWork 运行表清空（异步轮询）→ 冷重开审计。

## PARTIAL

无（第一批 5 项全部 PASS）。

## 共享问题（Codex）

无共享 diff。

## 待实机条件

Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实 IME、读屏器（沿用口径）；真键盘 Alt+F4（WM_CLOSE 等价已取证）。

## 命令与退出码

- `go build ./...` 0；`go vet ./cmd/opstool/` 0；`gofmt -l`（本线文件）空
- `go test ./...` → 15 包 ok，0 失败
