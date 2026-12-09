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
