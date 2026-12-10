# SSH 连接与 SFTP 工作区 · 夜间交付记录 (codex/ssh-workbench-overnight, 基线 dfe79816)

## 本轮新增（关键缺失补齐）
- `ssh: wire SSHAutoReconnect into live sessions` (`c944892a`)
  - 新增 `cmd/opstool/ssh_reconnect_windows.go`：`scheduleSSHAutoReconnect` / `cancelSSHAutoReconnect`。
  - 仅在「设置 SSHAutoReconnect 开启 + 会话因意外中断 + 未超上限(3)」时自动重连；
    用户主动断开、正常关闭、认证失败、指纹变化、凭据解析失败均不重连。
  - 每次重连 `gen++` 隔离旧会话事件；重连走已信任流程（`inspectAndPrompt`），不重放命令；可取消。
  - `disconnectSSH`/`closeSSHSession` 置 `userDisconnected` 并取消在途重连；成功连接清零计数；
    手动「重连」按钮重置计数与标志。
  - 新增 `zz_ssh_reconnect_test.go`：门控/代次/上限/取消 4+1 用例全过。

## 既有能力复核（已在基线中存在并覆盖测试，本轮未改其行为）
- 主机侧栏/SFTP 面板拖动与拖柄：复用 SQL/API `paintSQLSplitterHandle`（v4/v6 SSH 测试）。
- 主机列表过滤、滚动、键盘选择（v6/v7 SSH 测试）。
- 主机新增/编辑/删除/重启恢复/测试连接、凭据引用（v18/v19/v21/v31 followup 测试；`saveSSHHosts`/`loadLiveSSHHosts`）。
- 探活（服务可达，零凭据出站）与认证成功区分（`internal/adapters/ssh` dial/client/phase 测试）。
- 首次指纹确认/已信任复连/指纹变化阻断（`sshcfg` trust/pending 测试 + D41 UI 测试）。
- 双会话隔离、中文输入输出、长输出、切换/取消/关闭回收（v9/v10 SSH 测试、D63 live 测试）。
- SFTP 浏览/刷新/上级/下载进度/取消/离线查看/显式重试/覆盖确认、回读核对、临时文件清理、审计去重
  （`transfer_task`/`taskstore`/`sftpbrowse` 等大量测试 + v21/v22/v25 SFTP 测试）。

## 验证命令与结果
- go vet ./...                     通过 (0)
- go test ./internal/...           通过（含 sshcfg、adapters/ssh 全量：真 in-process SSH 测试服务 fxtest）
- go test ./cmd/opstool -run 'TestSSH|TestSsh|TestUIV*ModulesSSH|TestV2*SFTP|TestD63|TestSettingsSSH|TestSSHAutoReconnect|...'  通过
- go test ./cmd/opstool (全量)     仅 2 项预先存在的 DIB 排布 flake：
    TestSQLSplittersShareHandleFeedback / TestSnippetManagerKeepsItsWindowDuringAddAndEdit
    —— 单独运行通过；已在 API 工作树于基线 dfe79816 全量复现同样失败，与本轮 SSH 改动无关。
- scripts/build.ps1                x64 + x86 构建成功
- dist\OpsTool-Demo-x64.exe -smoke -render gdi   exit 0
- dist\OpsTool-Demo-x86.exe -smoke -render gdi   exit 0

## 产物
- dist\OpsTool-Demo-x64.exe  36,887,040 B  SHA256 5D000FBB598A416CA7D39992855DEE8CF628E0B460FA59D036838CA907717813
- dist\OpsTool-Demo-x86.exe  28,686,848 B  SHA256 E34007F6E4EA246D73E32E19A8FE00E85CBEA8352A16A4E2F129D4EB999A5C9F

## 未验证 / 依赖外部条件
- 真实远端 sshd 主机的端到端实机（中文路径下载、真实指纹轮换、真实网络中断触发的自动重连）：
  本会话仅有 in-process 测试服务与 GDI 冒烟，无交互式桌面与真实远端主机；
  应用层的自动重连门控/代次/取消已由单测覆盖，真实网络中断时序需人工在测试主机复核。
- 亮/暗 ×100%/125% DPI 下拖动/下拉/弹窗的实际鼠标操作：单测覆盖布局，实机人工待复核。

---
## 复核修复 + 补做（2026-12-10）

### 实际新增/修复
1. **修复正常退出误重连（真实会话）** — `internal/adapters/ssh/close_reason.go`：会话关闭分类 `remote-exit / local / interrupt`；
   输出泵遇 EOF 时用 `sess.Wait()` + `exit-status` 判定（远端干净退出 vs 传输中断），本地 Close 标注 `local`。
   `cmd/opstool/ssh_live_ui_windows.go` 依 `ssh.ClassifyClose(err)` 决策：仅 `interrupt` 才自动重连；远端退出/本地断开/设置关闭均不重连。
   验收（真实回环会话入口，非仅调度函数）：
   - 适配器：`TestCloseKindRemoteExit` / `TestCloseKindLocalClose` / `TestCloseKindInterrupt`（fxtest：exit 命令发 exit-status；CloseConns 模拟断线）。
   - UI 真机入口：`TestSSHReconnectLiveRemoteExitNoReconnect`（零重连）、`TestSSHReconnectLiveInterruptReconnects`（确尝试、状态=连接中、可取消）、
     `TestSSHReconnectLiveSettingOffNoReconnect`、`TestSSHReconnectLiveUserDisconnectNoReconnect`。
2. **主机侧栏 + SFTP 面板拖动** — `cmd/opstool/ssh_panels_windows.go`：`sshSidebarWidth`/`sshSftpWidth` 钳位（min/max、窄窗保留终端宽度），
   `paint_ssh_windows.go` 复用 `paintSQLSplitterHandle` 画两处居中拖柄，`interaction_windows.go` 接入拖动开始/移动/结束（捕获、DPI），
   拖动结束 `syncSSHActivePTY` 重算列/行并下发远端 resize（仅当前活动会话）。
   验收：`TestSSHSidebarWidthClamp`、`TestSSHSftpWidthClamp`、`TestSSHDragEndResizesActivePTY`。
3. **按真实界面复核 + 补齐缺失入口** — 复核发现此前**缺主机列表过滤、滚动、键盘选择与「测试连接」探活入口**，本轮补齐：
   `ssh_hostlist_windows.go`：`sshFilteredHosts`（名称/地址/端口/用户）、`probeSSHHost`（先 `InspectHostKey` 判服务可达零凭据，
   再 `Ping` 判认证成功，两级结论）、`sshHostListKey`（↑/↓ 选择、PgUp/PgDn 滚动）；`paintSSHHosts` 增过滤框/滚动/选中高亮/每行「测」按钮；
   侧栏滚轮滚动。验收：`TestSSHHostFilter`、`TestSSHHostKeyboardNav`、`TestSSHHostProbeReachableVsAuth`（真实 fxtest：认证成功 vs 认证失败分别提示）。
   说明：Enter 不抢占，交既有焦点派发（避免破坏 sftp-download/指纹确认的 Enter）。

### 本轮提交
- 53d38ca0 关闭分类+按分类自动重连；9c0a0296 面板拖动+PTY 同步；10434fc9 主机过滤/键盘/测试连接；（附 62a 复合“限制键盘只走方向键”紧随）

### 验证
- go vet ./...  通过
- go test ./internal/...  通过（adapters/ssh 全量 + close_reason 新测试）
- go test ./cmd/opstool  仅 2 项既有 DIB flake：TestSQLSplittersShareHandleFeedback / TestSnippetManagerKeepsItsWindowDuringAddAndEdit
  （单独运行通过；基线 dfe79816 全量同样失败，与本轮无关）
- scripts/build.ps1  x64 + x86 成功；双架构 -smoke -render gdi 均 exit 0

### 本轮产物
- dist\OpsTool-Demo-x64.exe  36,915,200 B  SHA256 1BC4B269F7E70325172D2EE01C072DBF711E8ECB762068730758130D00002760
- dist\OpsTool-Demo-x86.exe  28,711,424 B  SHA256 E7A963EB8E9B2F931CD9F9EC2B69391361AD9687DCCE046A383586ED39E5954B

### 未验证 / 依赖外部条件
- 真实远端 sshd 主机的端到端实机（真实网络中断时序、真实指纹轮换、中文路径真实下载）未在授权测试主机复核；
  关闭分类与自动重连的应用层逻辑已由 fxtest 真实会话入口覆盖。
- 亮/暗 ×100%/125% DPI 下拖动/下拉/弹窗的实际鼠标操作未人工实机复核（布局与钳位由单测覆盖）。
