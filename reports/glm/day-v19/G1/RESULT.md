# G1 · SFTP 原生保存对话框三步 · RESULT

Status: PARTIAL

Evidence: LOOPBACK|checks/G1-driver.log
Evidence: INJECT|checks/G1-inject-run.log
Evidence: LOCAL|checks/G1-app-instrument.err

## 真实层完成部分（本机测试进程 PID/HWND 归属验证后）

- **取消路径完整通过**：点击下载行 → 原生"下载文件 day18-g1.log"对话框真实打开（03A-dialog-cancel.png）→ BM_CLICK 取消 → 目标文件 ABSENT、零临时文件。
- **回焦验证通过**：Enter 经焦点链重派发 → 对话框再次打开（09-focus-reopen.png）→ 取消收尾。
- 真机链路：连接 fxtest 回环（已连接 + s1> echo ready）→ 抽屉列举（中文/零字节齐）→ 下载入口命中。

## G5 关联发现（收束 day-v18 默认名异常，详见 G5）

1. 原生另存为机制本身正常：裸进程探针与真实应用中对话框均打开并等待输入（app-run.err 仪器化记录 `dialog opening` 且持续阻塞）。
2. day-v18 的"瞬间返回默认名"实为**检测缺陷 + 桌面锁定干扰**：FindWindowW/ExW 枚举不到其他进程的被拥有模态对话框（EnumWindows 可见、FindWindow 盲区——本日实证）；且驱动自身后续 SendKeys(ENTER) 落在开着的对话框上误触"保存"→ 以默认名写入 CWD（day-v18 CWD 文件内容=最后注入源，逐字节核对成立）。
3. 修复：检测改走 EnumWindows+GetWindowTextW（本线驱动）；startDownload 对话框改 postToUI 延迟打开（消除消息处理器内重入模态，本线所有权内修复）。

## 未完成 → PARTIAL

拒绝覆盖/接受覆盖两步被**工作站锁定**截断：PATH-B/C 期间锁屏（08C 截图为锁屏），模态对话框僵持、CopyFromScreen 句柄无效。取消/回焦两验收件已取证。

## 补测条件

独占授权桌面（解锁状态）复跑 checks/G1-driver-script.ps1——PATH-B/C 逻辑已就绪（WM_SETTEXT 写路径 + BM_CLICK 保存 + MessageBox 否/是 + 前后 SHA256）。

（检查点前移：ops_windows.go 共享入口改动撤销，修复建议移交 G5/Codex。）

（检查点同步提交。）
