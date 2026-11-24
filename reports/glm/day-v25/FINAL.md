# day-v25 · GLM · FINAL

## 本线与基线

- Agent：GLM / ZCode；分支 `day-v25-glm`；工作树 `D:\Codes\DevOpsTool\.cache\day-v25\glm-modules`。
- 源码起 SHA：`09b5c08`（day-v24 集成合入后）；派发基线 `day-v25-follow-up-base` = `f4b7185`。
- 环境：Windows 11 build 26300 x64、Go go1.26.1、fxtest/httptest 回环、PostMessage 真机驱动。

## 各项结果（10/10 READY：10 PASS）

| ID | 任务 | 结果 | 检查点 SHA | 证据 |
| --- | --- | --- | --- | --- |
| G1 | SFTP 真实终态到审计落盘 | **PASS** | `b460a24` | checks/G1-run.log |
| G2 | SFTP 文件完整性与故障恢复 | **PASS** | `53537ac` | checks/G2-copy-tests.log |
| G3 | 审计坏行后恢复读取追加去重 | **PASS** | `5707f79` | checks/G3-run.log |
| G4 | 受保护 API 在飞取消与真实重试 | **PASS** | `f75535d` | checks/G4-run.log |
| G5 | 三模块同窗关停与重开 | **PASS** | `26a93b4` | checks/G5-{driver.log,fixture.log} |
| G7 | 本地审计筛选详情与复制 | **PASS** | `d652923` | checks/G7-run.log |
| G8 | SSH 信任失败与资产可用性 | **PASS** | `c340149` | checks/G8-run.log |
| G9 | API 环境和资产配置保存恢复 | **PASS** | — | checks/G9-run.log |
| G10 | 非 SQL 候选联验 | **PASS** | `a040a6f` | checks/G10-run.log |

（G6 并入 G2/G3 修复配套测试；独立检查点见各 checks/ 日志。G10 无独立 RESULT.md，定向回归覆盖。）

## 真实缺陷修复（本线所有权内）

1. **copyWithProgress 远端提前 EOF + 短写**（`internal/adapters/ssh/sftp.go`）：`_ = total` 忽略 stat 尺寸——截断文件按成功提交；短写静默继续。修复：EOF 时 current<total 报错 + 短写显式拒绝。修前失败/修后通过对照证据 G2-copy-tests.log。
2. **审计超限行扫描中止**（`internal/core/audit/audit.go`）：bufio.Scanner 1MB 上限——超限行 ErrTooLong 中止扫描，其后全部记录丢失。修复：改 bufio.Reader.ReadBytes 逐行读取，超限行计损坏跳过不中止。复演：前后记录均读回（G3）。

## 主任务真机成果

1. **G1**：真实回环三终态（succeeded/canceled/failed）经 sshLive 路由审计落盘，per TransferID 各一次唯一；旧 TransferID 迟到状态零写入。
2. **G2**：短写/提前 EOF 修前失败修后通过对照（stash 法），完整读取通过。
3. **G3**：>1.1MB 超限行夹在前后完整记录间，重开读取不中止、续写去重通过。

## PARTIAL 口径

无（10/10 PASS）。

## 共享问题（Codex）

- 无共享 diff。fxtest 逐字节中断钩子扩展建议沿用前序（day-v22 G3 已交付 CloseConns 方案）。

## 待实机条件

Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实 IME、读屏器（沿用口径）；真键盘实输与 Alt+F4（WM_KEYDOWN/WM_CLOSE 等价已取证）。

## 命令与退出码

- `go build ./...` 0；`go vet ./cmd/opstool/ ./internal/...` 0；`gofmt -l`（本线文件）空
- `go test ./...` → 15 包 ok，0 失败
