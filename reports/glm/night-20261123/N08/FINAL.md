# N08 · G201–G230 最终报告（非 SQL 异常状态与恢复）

## 环境与摘要

- Agent：GLM / ZCode（夜间线）；工作目录：`D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui`
- start：`night-20261123-N08-start`（= N06-end `100417b`）；**end：`night-20261123-N08-end`**（见 tags）
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**
- 摘要：22 个异常/恢复回归；**1 处产品修复**——空侧栏（无集合/搜索无结果）保留「新建请求」入口（G202）；秘密值全路径不外显（G206/G207）；取消/失败/超时后发送恢复（G205）；SFTP 代次守卫/断开抽屉/传输状态机（G216–G219）；空缺 vs 无匹配文案分立（G221）；服务层持久化套件佐证（G225）。

## 测试命令与退出码（G228）

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go test ./cmd/opstool/`（含 22 个 N08 回归） | 0 | ok |
| `go test ./...` | 0 | 16 包 ok |
| `go vet ./...` | 0 | 干净 |
| `-smoke` / `-paintprobe` / `-keyboardprobe` | 0 | 全 PASS |
| `go test ./internal/core/{apicfg,assets,credentials}/`（G225） | 0 | ok |

## 截图（shots/，4 张 + batch.ps1）

api-err-dark.png（深色 1440×900）、ssh-disconnected-dark.png（紧凑深色）、api-narrow-err.png（800×600 窄窗错误）、ssh-prompt-recovery.png（指纹恢复样本）。全部 Demo 数据。

## 待验与影响

| 项 | 状态 | 影响 |
| --- | --- | --- |
| 下载启动原生对话框 | 承接 N04 G158 PARTIAL | 状态机级已覆盖；人工路径待验 |
| demo mock errKind 分类 | 记录（服务层） | UI 已兼容回退 |
| Codex 共享接线 6 项 | G199 归档维持 | 不阻塞 |
| 实机矩阵 | 待实机 | 模拟证据已固化 |

## 30 轮对照表

见 PROGRESS.csv（每轮一行，证据 SHA d02783a + 终提交）；逐轮证据描述含测试名与断言要点。
