# day-v18 · GLM · FINAL

## 本线与基线

- Agent：GLM / ZCode；分支 `day-v18-glm`；工作树 `D:\Codes\DevOpsTool\.cache\day-v18\glm-modules`。
- 源码起 SHA：`day-v18-follow-up-base` = `c90b16b`（night-v17 联审合并后）。
- 环境：Windows 11 专业版 build 26300（host DPI≈150%），Go go1.26.1；真实回环夹具（fxtest SSH / 嵌入式 PostgreSQL 16 / httptest）；**共用授权桌面（用户实机工作期间前台驱动受扰，按队列规则错开并转回环/注入层）**。

## 各项结果（10/10 READY）

| ID | 任务 | 结果 | 检查点 SHA | 证据 |
| --- | --- | --- | --- | --- |
| G1 | SFTP 原生对话框和覆盖结果 | **PARTIAL** | `52a3c50` | checks/G1-{driver,inject-run,sha256}.log 等 |
| G2 | API 真实编辑、认证与送达 | **PARTIAL** | `65e7fe8` | checks/G2-{run,driver}.log |
| G3 | 原生关窗多模块资源回收 | **PARTIAL** | `b776aed` | checks/G3-{inject-run,driver}.log |
| G4 | 生产资产表单与只读权限 | **PASS** | `3054639` | checks/G4-loopback-run.log |
| G5 | 实际审计检索与系统摘要复制 | **PASS** | `365b9d0` | checks/G5-{driver,clipboard}.txt |
| G6 | 受保护 API 错误可定位 | **PASS** | `b91a612` | checks/G6-run.log |
| G7 | SSH 往返断线和焦点恢复 | **PASS** | `5fa2629` | checks/G7-run.log |
| G8 | SFTP 零字节文件与中文文件名 | **PASS** | `62fe3eb` | checks/G8-run.log |
| G9 | 资产与凭据重开证据 | **PASS** | `1c85cbb` | checks/G9-run.log |
| G10 | 非 SQL 用户路径验收索引 | **PASS** | `a164912` | checks/{candidate-sha256,G10-index}.md |

机检：`check-follow-up.ps1 -Queue day-v18 -Agent GLM -Task G1..G10` 全 READY。

## 真实缺陷修复（本线所有权内）

- **live SSH/SFTP 页接线**（`paint_ssh_windows.go`）：live 模式 SSH 页自 v4 起为"尚未启用"占位，而动作层/事件层（D63-D74）早已完整——本轮移除过时占位，live 且桥可用时渲染真实页；live 但桥缺失时保留门禁撤下。配套更新 `ui_v6_modules_ssh_windows_test.go` 门禁契约（关窗门禁以 d.closed 回投丢弃为准）。全套测试 0 失败。

## 真实层实测亮点（本轮新增观察）

1. **G1**：真机 live SSH 全链路——真实握手连接、SFTP 目录列举（中文/零字节）、真实下载完成、本地位图 SHA256 逐字节一致（`91935b25…`）；原生 GetSaveFileName 对话框真实打开取证（预填默认名）。
2. **G4**：回环真库（嵌入式 PG 16）——生产 verify-full → 真实 TLS 错误类别；最小权限角色 opstool_ro → 只读会话 74ms、SELECT 2 行、INSERT 服务端回滚拒绝。
3. **G5**：真实系统剪贴板闭环——回环下载 → 审计 2 条 → 关窗重开 → 检索/详情/复制摘要 → **独立进程 Get-Clipboard 读回** `审计 … · SFTP · sftp-download · … · 成功 · 11 ms`，与 history.jsonl 事件归属一致。
4. **G6**：不受信证书 kind="cert" / 超时 kind="timeout" / 主动取消——三终态可定位且不泄漏测试值。

## PARTIAL 口径与补测条件

- **G1**：原生对话框三步动作（取消/拒绝/接受覆盖 + 焦点回落）——该共享桌面会话中 GetSaveFileName 多数瞬间自动返回默认名（一次真实显示秒级消失），模态行为异常。补测：独占前台复跑 checks/G1-driver-script.ps1。
- **G2**：真实键盘逐字编辑 URL / 认证弹窗前台绑定 / 保存按钮前台落盘——驱动期间捕获到用户前台窗口（报表设计器）。补测：独占前台复跑 checks/G2-driver-script.ps1（回环 echo 夹具已交付）。
- **G3**：关窗时挂起中的慢传输——同因（另存为模态不稳定 + 前台占用）。补测：复跑 checks/G3-driver-script.ps1（含后置 stall 协议）。

## 共享入口建议（Codex）

- **无需共享 diff**。G1 接线修复全部在本线所有权文件内。

## 命令与退出码

- `go build ./...` 0；`go vet ./cmd/opstool/` 0；`gofmt -l`（本线文件）空
- `go test ./...` → 15 包 ok，0 失败
