# D6 · 多编辑器生命周期资源压力 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D6-paintprobe-x3.log
Evidence: LOCAL|checks/D6-stress-run.log
Evidence: INJECT|checks/D6-multieditor-stress.ps1

## 结论

- 资源稳定性实测（LOCAL）：重复 3 次 `-paintprobe` 每轮 `gdi-handles start=104 end=103 delta=-1`（无 GDI 泄漏）、`RESULT=PASS`；用可复跑 stress 探针在真实窗口（PID=83412/HWND=3015754）连续采样 5 批，**句柄数恒定 222（HANDLE_TREND first=222 last=222）**、工作集恒定、干净关窗（D6_STRESS_DONE）。
- 每个会话的生命周期簿记：`removeQuerySession` → `releasePane(id)`（`pane.Destroy()` + `delete(d.panes,id)`）；`ensurePane` 仅在缺失时创建；关闭标签即释放对应 Scintilla 实例，不残留。
- **真实"重复创建/切换/关闭多个原生 Scintilla 编辑器并核对每批次实例数/遗留窗口任务输出"** 需要独占授权前台进行真实建标签/关闭交互（headless 无法创建真实 Pane 并驱动多会话），故该前台资源压力路径 **PARTIAL**（资源稳定趋势 + 簿记 + 可复跑脚本已给）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。真实窗口进程 + 内存 GDI 探针；无独占前台多会话交互。

## 已验

- LOCAL `checks/D6-paintprobe-x3.log`：×3 轮 gdi-handles 104→103（-1），RESULT=PASS（重复全帧绘制不增长 GDI）。
- LOCAL `checks/D6-stress-run.log`：真实进程 5 批采样 handles=222 恒定、wsBytes 恒定、PostMessage WM_CLOSE 正常退出。
- 代码簿记（`native_windows.go`）：`releasePane`→`pane.Destroy()`+`delete(d.panes,id)`；`interaction_windows.go removeQuerySession`→`d.releasePane(...)`（关闭即释放）。
- 可复跑探针：`checks/D6-multieditor-stress.ps1`（采样目标进程 WorkingSet/HandleCount 趋势）。

## 保留 / DevTools 适配（R05/R10）

- 参考 DevTools R05/R10。落点：`native_windows.go ensurePane/releasePane`、`interaction_windows.go removeQuerySession`、`paint_probe_windows.go runPaintProbe`（GDI 句柄统计）。

## 预期 vs 实际

- 预期：重复创建/切换/关闭多个原生编辑器，记录激活实例、实际释放、任务输出是否发生遗留窗口；每批次窗口/GDI 资源趋势。
- 实际：重复绘制 GDI 无泄漏 + 真实进程句柄/内存恒定 + 释放簿记正确（LOCAL/INJECT）；**多会话真实创建/关闭的实例数与遗留窗口任务核对待前台**（PARTIAL）。

## 失败条件 / 缺什么

- 缺：**独占授权前台**，真实建 10+ 标签并逐批关闭，用 `D6-multieditor-stress.ps1`（或 tasklist/GDI 计数）核对每批次 Scintilla 实例数与句柄随关闭递减，确认无遗留窗口执行后台任务。

## 补测步骤

1. 独占前台启动，开 10+ SQL 会话（合成 SQL），每会话触发一次查询。
2. 逐批关闭前/中/后标签，运行 `D6-multieditor-stress.ps1` 采样或任务管理器记录 GDI/句柄/句柄趋势。
3. 核对关闭会话的查询任务输出不再落到遗留窗口；起止状态对比。

## 命令与退出码

```
go run ./cmd/opstool -render gdi -paintprobe                     # exit 0，RESULT=PASS（×3 gdi 104→103）
pwsh reports/deepseek/night-v17/D6/checks/D6-multieditor-stress.ps1 -Exe dist/opstool-v17-x64.exe -Batches 5   # exit 0，HANDLE_TREND 恒定
```

## 源码改动（本线所有权内）

- 无产品源码改动。证据脚本 `checks/D6-multieditor-stress.ps1` + 两份运行日志。
