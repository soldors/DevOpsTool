# V710 · G531–G560 最终报告（非 SQL 交付验收与关窗恢复）

## 环境

- 分支 `v7-glm`；起 `v7-V710-start`（= V708-end 20625c0）→ **终 `v7-V710-end`**；Windows 11、96 DPI 实机 + 模拟 120/144、Demo/回环/隔离 live 配置
- 参考 R10：DevTools `Shell.Shutdown`、`ssh_terminal Shutdown/shutdownTabsConcurrently` @ 8970b93（checks/G532-devtools.md）
- 30 轮：**29 PASS + 1 PARTIAL（G551 原生对话框需前台）+ 0 BLOCKED**

## 本包产品改动（GLM 所有权内）

| 文件 | 改动 |
| --- | --- |
| `ui_v7_modules_shutdown_windows.go`（新增） | `sshShutdownAll(d, timeout)`：R10 并发收尾采纳——每会话 goroutine 取消工作+断开，限时聚合错误（窗口关闭处理器，待 Codex 接 WM_CLOSE 入口） |
| `ui_v7_modules_shutdown_windows_test.go`（新增） | 5 回归（关窗基线/快速切换迟到事件/不可写目录/门禁清点/下载完整性） |

## 30 轮要点

- G531–G535：五包对齐、R10 阅读、确定性夹具、关窗基线（无请求/单会话/API+SFTP 并发、3s 限时）、审计唯一写入方
- G536–G540：快速切换+迟到事件、关窗取消 API、下载中断开/关窗回收、后台退出不阻塞 UI、凭据弹窗/测试/发送共存
- G541–G545：不可写目录就地门禁、无泄漏、持久化兼容、就地反馈、终态 action ID 对照
- G546–G550：门禁套件清点（API 受保护出站/SSH 信任/SFTP 覆盖/SQL 只读）、浅深+DPI 矩阵、局部刷新、句柄/临时文件、真实窗口样本
- G551–G555：原生对话框 PARTIAL 登记、全量含 live、双架构、环境矩阵、所有权复查
- G556–G560：150 轮台账、参考出处核对、接线优先级、SHA 连续性、结项

## 命令与退出码（G552/G553 实测）

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go test ./...` | 0 | 16 包 ok（含 live 路径夹具） |
| `go vet ./...` | 0 | 干净 |
| `-smoke` / `-paintprobe` / `-keyboardprobe`（light+dark） | 0 | 全 PASS |
| `CGO_ENABLED=0 GOARCH=amd64 / 386` | 0 | X64_OK / X86_OK（dist/，同机构建） |

## 截图

shots/final-*-{light,dark}×5 页、dpi120/144、compact + batch.ps1。

## 环境矩阵（G554）

| 条件 | 状态 |
| --- | --- |
| Win11 GDI + 模拟 96/120/144 | 本机已验 |
| Win7 SP1 x64/x86 实跑、Win10、RDP | 待实机（双架构候选已建） |
| 读屏（UIA 独立安排）、IME 实输 | 待实机 |
| 原生另存为/连接保存 E2E | 待前台（G551 PARTIAL） |

## 真实主机与权限（G469 承接）

真实外部 SSH/PostgreSQL 待授权环境；下载范围保持只限下载（SFTP 只读浏览+下载，无上传/删除）。
