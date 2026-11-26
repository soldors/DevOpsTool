# G34-03 · FINAL
轮次 G3951–G4000 · start `v34-G34-03-start`。
## 状态（50/50：19 PASS / 31 PARTIAL / 0 BLOCKED）
- 传输任务展示 G3951–G3955：全 PASS（复用 SFTP 抽屉/进度/断线 UI 套件）
- 失败提示 G3956–G3960：全 PASS（断线/截断/忙碌/取消/失败恢复）
- 重试入口 G3961–G3965：**PARTIAL**（需真实 SSH/SFTP 服务取得实际 TransferID）
- 覆盖确认 G3966–G3970：**PARTIAL**（G3968/G3969 LOCAL 原生对话框；其余需真实传输）
- 取消前与关闭 G3971–G3975：**PARTIAL**（需真实传输在途）
- 目录与任务隔离 G3976–G3980：**PARTIAL**（需真实传输事件流）
- 键盘与焦点 G3981–G3983 PASS；**G3984/G3985 PARTIAL(LOCAL)**
- 文件与审计 G3986–G3994 PARTIAL；G3995 PASS（关闭回收）
- 包交接 G3996–G4000：全 PASS
## 产品改动
本包未新增产品代码：全部为本机可执行 UI 断言与缺项登记（真实 SFTP 传输需授权服务）。
## 证据
`checks/G34-03-ssh-sftp-ui.jsonl`（28 用例全通过）+ 各 PARTIAL 说明 + 交接文档。
