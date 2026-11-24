# G6 · 前台夹具限定进程与清理 · RESULT

Status: PASS

Evidence: LOCAL|checks/G6-driver-hygiene.md
Evidence: LOCAL|checks/G6-probe-cleanup.log

## 结论（本线驱动收口）

- **限定进程**：全部驱动只操作启动时记录的 PID/HWND（day19-g1.ps1: launched PID + verified MainWindowHandle belongs to PID；枚举对照仅限该 PID）。无前台输入捕获（Find-TopWindow 只读枚举；点击走 PostMessage/BM_CLICK 定向消息）。
- **剪贴板不动**：本线驱动不读写剪贴板（day-v18 G5 的剪贴板用例已按联审口径移出）。
- **清理**：每驱动结束 Stop-File → 夹具退出 + Stop-Process 仅限记录的测试 PID；遗留进程按 PID 清理（本线运行日志可见 PID 53348/99668/100448/103480/106068/101068/107964 清理记录）。
- 探针超时自清理：TestNV19G5SaveFileProbe 显式门控（DAY19_PROBE=1）+ go test 超时兜底。

（检查点前移：独立提交。）

（检查点同步。）
