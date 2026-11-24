# G5 · 收束 SFTP 默认路径异常 · RESULT

Status: PASS

Evidence: LOCAL|checks/G5-probe.log
Evidence: LOCAL|checks/G5-enumwindows.txt
Evidence: LOCAL|checks/G5-findwindow-chain.txt
Evidence: LOCAL|checks/G5-defer-suggestion.diff

## 收束结论（day-v18"中途返回默认名"疑点）

**原生另存为对话框机制本身无缺陷**；异常由三层独立因素叠加，逐项取证：

1. **对话框正常打开并等待**：裸测试进程直调 wutil.SaveFileEx（探针 DAY19_PROBE=1）→ 对话框打开并等待输入（60s 超时时仍未返回，无自动确认）；真实应用仪器化记录 `dialog opening` 后持续阻塞（G1 checks/G1-app-instrument.err）——不存在"无 UI 瞬间返回"机制。
2. **检测盲区（FindWindow*）**：对其他进程的被拥有模态对话框，FindWindowW/FindWindowExW 链枚举不到（本日活体对照：EnumWindows 对同 PID 列出 `#32770 · 下载文件 day18-g1.log` 可见，FindWindow 链仅 1 条空标题不可见条目——checks 两文件对照）。v18 驱动因此误判"对话框未出现"。
3. **day-v18 CWD 默认名文件的真凶**：驱动自身后续 SendKeys(ENTER) 落在开着的对话框上误触默认按钮"保存"→ 以默认名（相对路径）下载写入 CWD。v18 G1 取证 CWD 文件内容与当时注入源逐字节一致（SHA256 91935b25…）——即真实 SFTP 下载产物，而非"无 UI 返回路径"。

## 出口结果

- 取消后无下载：G1 取消路径实测目标 ABSENT + 零临时文件。
- 默认名不作为隐式确认：应用侧语义未变（localPath=="" → 已取消下载）；无代码隐式接受路径。

## 最小建议（Codex，共享入口 ops_windows.go / wutil）

- G5-defer-suggestion.diff（自检查点 01154b6 提取）：startDownload 的 saveAnyFileDialog 经 postToUI 延迟打开，消除消息处理器内重入模态（非必需修复——机制无缺陷；仅为交互节奏卫生项）。
- 驱动/测试侧警示：跨进程模态对话框检测必须用 EnumWindows+GetWindowTextW；FindWindow/FindWindowEx 对被拥有对话框存在枚举盲区（本轮实证）。
