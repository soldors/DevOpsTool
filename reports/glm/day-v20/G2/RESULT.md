# G2 · 固化原生对话框检测夹具 · RESULT

Status: PASS

Evidence: LOCAL|checks/G2-fixture.log

## 结论（隔离测试窗状态机复演，纯合成窗体）

检测状态机四态全部复演通过（checks/G2-fixture.log，脚本 G2-fixture-script.ps1）：

- **S1 dialog-new**：EnumWindows+Unicode 标题匹配命中本测试窗（hwnd/pid 归属本夹具进程 126724）。
- **S2 not-operable**：异标题外窗存在时对话框匹配器从不拦截（模式只认"下载文件"族；外窗标题不命中）。
- **S3 canceled/timeout**：对话框窗关闭后匹配安全归零（超时/取消分支退出的依据）。
- **S4 清理**：仅关闭本夹具进程创建的窗口（PID 记录 126724；外窗由其自身进程关闭）。

固化内容：Find-TopWindow（EnumWindows+GetWindowTextW+可见性过滤+PID 归属）与四态判定已入 G1/G5 驱动脚本同款（day19/day20 驱动共用该检测），day-v19 的 FindWindow 盲区条件由此清除。

## 命令与退出码

`pwsh -NoProfile -File G2-fixture-script.ps1 -Evidence <dir>` → exit 0。
