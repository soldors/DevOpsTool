# N04 · G141–G170 最终报告（非 SQL 模块交互回归）

## 环境与摘要

- Agent：GLM / ZCode（夜间线）；工作目录：`D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui`
- start：`night-20261123-N04-start`（= N02-end `4ef68c4`）；**end：`night-20261123-N04-end`**（见 tags）
- 30 轮：**29 PASS + 1 PARTIAL（G158）+ 0 BLOCKED**
- 摘要：五页动作矩阵齐全；mock 发送/取消/迟到响应守卫验证；认证弹窗与脱敏；SSH 表单/指纹阻断/重连/SFTP 输入归属与中文目录；追踪/审计/资产复跑；DPI 96/120/144 锚点等比；深色五页矩阵；全量门禁通过。

## 30 轮一览（详见 PROGRESS.csv）

| 组 | 轮次 | 结果 |
| --- | --- | --- |
| API 导航/编辑 | G141–G145 | 5 PASS（矩阵 34 动作、搜索/折叠/切换/滚动、编辑态保持、环境切换） |
| API 收发/响应 | G146–G150 | 5 PASS（mock 成功/失败/取消、认证弹窗、迟到响应双守卫、脱敏截断、状态截图 6 张） |
| SSH 会话 | G151–G155 | 5 PASS（表单焦点序、指纹阻断、重连/切换、终端回绕、门禁+回环夹具证据） |
| SFTP | G156–G160 | 4 PASS + 1 PARTIAL（G158 启动路径需原生另存为；进度/取消/迟到语义已覆盖） |
| 列表三页 | G161–G165 | 5 PASS（门槛循环、来源一致、旧历史封顶、资产空态/选中、连接弹窗契约修正） |
| 收口 | G166–G170 | 5 PASS（DPI 等比、深色矩阵、全量门禁、遗留清单、结项） |

## 测试命令与退出码（G168 实测）

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go test ./...` | 0 | 16 包 ok（新增 22 个 N04 回归） |
| `go vet ./...` | 0 | 干净 |
| `-render gdi -smoke` / `-paintprobe` / `-keyboardprobe` / `-theme dark -keyboardprobe` | 0 | 全 PASS |
| `CGO_ENABLED=0 GOARCH=amd64 / 386 go build` | 0 | X64_OK / X86_OK |
| `go test ./internal/adapters/ssh/ -run "Trust|Fingerprint|SFTP"` | 0 | 回环夹具 4 测试 ok（G152 佐证） |

## 截图（shots/，16 张，Demo 数据）

api-{ok,err,timeout,404,compact,auth}.png · ssh-{form,prompt,disconnected,sftp}.png · live-gate-ssh.png（`-live -data-dir` 真实门禁）· batch*.ps1 可复跑。

## 待验与影响

| 项 | 状态 | 影响 |
| --- | --- | --- |
| G158 下载启动对话框路径 | PARTIAL | 人工验证另存为+覆盖确认；headless 无法自动化 |
| demo mock 错误无 errKind | 记录 | 徽标回退「请求失败」；live 路径不受影响 |
| inv-kind-pick / inv-env-pick 接线 | Codex | 维持 N02 申请 |
| 实机矩阵 | 待实机 | 模拟 DPI/探针替代证据已固化 |
