# P34 混合资源长跑与性能回归验收（RESOURCE_STRESS）

本文说明 WinUI 框架级混合资源长跑、回收一致性、大对象有界释放与固定视口基准的测试入口、测量口径、产物格式与复核方法。所有实现均为纯 Go、`CGO_ENABLED=0`，支持 `windows/amd64` 与 `windows/386`、Win7 SP1+，沿用包内既有 `TestMain`（`host.RunChecks`）创建的独立非交互窗口站/桌面与 `KILL_ON_JOB_CLOSE` Job 收敛。不修改生产代码、`TestMain`、共用脚本、`go.mod` 或公开 API，不设置 `WINUI_CHECK_DESKTOP`，不操作系统剪贴板，保持系统 `TEMP`/`TMP`/`LOCALAPPDATA` 与既有 D 盘 Go 缓存配置不变。

## 1. 文件与入口

- 测试与基准：`framework/winui/uitest/p34_mixed_windows_test.go`（`package uitest`，只依赖标准库、`github.com/soldors/winui/{gfx,host,internal/win32,widget}` 与 `golang.org/x/sys/windows`）。
- 长跑与报告脚本：`framework/winui/scripts/stress-mixed.ps1`（兼容 Windows PowerShell 5.1 与 PowerShell 7+，纯 ASCII 源码避免 5.1 无 BOM 编码歧义）。
- 说明文档：`framework/winui/docs/RESOURCE_STRESS.md`。

### 新增测试与基准清单

默认 `go test` 直接运行完整但短的循环：没有任何测试默认等待 30 分钟，也没有任何测试默认 `Skip`。

| 名称 | 默认耗时量级 | 职责 |
| --- | ---: | --- |
| `TestP34MixedResources` | ~12–14 s | 预热（含完整 >2 s 隐藏回收）后默认有效测量窗口 6 s（`requested_minutes=0.1`），脚本通过环境变量 `WINUI_P34_MIXED_MINUTES` 显式选长跑时长。 |
| `TestP34MillionTableViewportAndBatchGuard` | <0.3 s | 百万行 O(1) 全选、批量超限拒绝不物化单元格、TSV 超限拒绝、小/百万行固定视口 `CellText` 计数对照。 |
| `TestP34ReclaimGDIAndRestoreSerial` | ~2.31 s | 串行单窗口 >2 s 隐藏回收：P17 进程 GDI 下降门禁（`gHidden < gBefore`）、隐藏/恢复像素逐字节一致、隐藏 `Snapshot` 后不残留 GDI。 |
| `TestP34TextViewStaleCallbackAndCancelIsolation` | <0.3 s | 有界分片跨 CRLF 输入、同步分批取消与替换（独立 `strings.Count` 预言机核对）、超限缓存稀疏 `NextMatch`、有界源逐出与 `Reset` 释放、关窗取消旧后台 worker（`ActiveWorkers==0`）及旧缓存不变、新窗口新搜索不受污染。 |
| `TestP34ReportValidationGo` | <0.01 s | Go 报告校验函数 `p34ValidateRun` 的 1 组合成合法样本通过 + 22 组损坏变体逐一拒绝。 |
| `TestP34ReportValidation` | ~4–5 s | 通过 Windows PowerShell 5.1 对 `stress-mixed.ps1 -ValidateOnly` 运行 22 个临时合成用例（1 正例 + 21 负例，全部位于 `t.TempDir()`）并核对直接 `powershell.exe -File` 调用的真实进程退出码。 |
| `TestP34ScriptLiveGuards` | ~6 s | live 模式守卫负例：已存在 `-OutDir` 拒绝且不改动原文件、仓库内 `-OutDir` 拒绝且不创建目录、假子进程“打印 PASS 但无匹配测试/无摘要行”与“子进程退出码 7”均返回非零，且失败后进程环境变量完全还原。 |
| `BenchmarkP34TableViewport` | `-benchtime=300ms` | 子基准 `rows200`、`rows1000000`：同一固定视口（`Offset=20`）、同一固定值池，输出 `ns/op`、`B/op`、`allocs/op`、`cell_text_calls`、`visible_rows`，断言两档行数 `cell_text_calls` 相等。 |
| `BenchmarkP34TextViewViewport` | `-benchtime=300ms` | 子基准 `lines200`、`lines1000000`：同一固定 `TextView` 视口，输出 `ns/op`、`B/op`、`allocs/op`、`at_calls_per_frame`、`visible_rows`。 |

> 注意：校验类测试中的合成样本只用于验证校验器和退出码语义，绝不写入 `$logDir` 冒充真实长跑结果。

## 2. 有效负载时长、UI 调度与场景循环

### 2.1 单调时钟与有效测量窗口

1. 窗口和夹具构造（固定值池百万行 `p34MillionRows`、120,000 行有界分片日志、12,000 行大 Diff 与小状态数据）在测量时钟启动前完成。
2. `TestP34MixedResources` 启动即让独立静态回收窗口 `rw` 连续运行“显示→隐藏 >2 s 回收→隐藏快照→恢复像素核对”循环，同时主混合状态机执行预热轮；必须同时满足预热轮数 `>= 6`（覆盖 96/120/144/168/192 DPI 与亮暗主题、模态、EDIT 挂载卸载、百万表格、大文本、Diff 替换）和预热期完整回收 `warmupReclaims >= 1` 才进入基线采样。所有一次性惰性 GDI/USER/窗口激活缓存均在基线前原语化。
3. 基线样本在回收暂停边界对齐稳态后采样，随后立即记录 `measureStart` 并开启有效测量时钟。测量结束条件在完整轮次边界检查：`time.Since(measureStart) >= targetNS` 且 `completedRounds >= minRounds` 且测量期完整回收 `reclaims >= 1`。`effective_ns` 为基线到末轮边界完成的单调时钟差（Go `time.Time` 单调读数），包含持续窗口消息泵送、真实重绘、后台搜索 worker 与真实 `WM_TIMER` 回收，不把编译、启动、预热或空等计入有效时长。
4. 外层脚本额外记录墙钟 `wall_seconds`（含编译、`RunChecks` 隔离桌面创建/销毁、预热和收尾）并校验 `wall_seconds >= effective_seconds`；`summary-*.json` 同时保留 `effective_ns`/`effective_seconds`/`target_ns` 和 `wall_seconds` 以便复核。

### 2.2 非阻塞 UI 调度

- 所有场景步骤在 `host.Run` 的 UI 线程执行，步骤间通过 `w.Post` 链式调度（`stepPosted` 守卫保证主链队列深度最多为 1），由 `win32.Pump()` 持续处理原生窗口消息、`WM_TIMER`（宿主 2 s 回收定时器）和绘制。
- 异步完成条件（临时窗/模态 `Done()` 关闭、关窗后 `ActiveWorkers==0`、关闭后旧缓存稳定）由 `time.AfterFunc` + `Post` 以 15 ms 间隔非阻塞轮询（`select { case <-w.Done(): default: }`），8 s 超时即判失败；不启动每轮 `<-Done()` 常驻 goroutine。UI 线程从不调用 `time.Sleep`，也不忙等。
- 主状态机每次推进和回收阶段切换均刷新独立进展计数器（`progress_steps`，原子记录最近进展时间戳）。独立看门狗定时器每 5 s 检查一次，超过 20 s 无进展立即记录失败并统一关闭全部窗口结束 `host.Run`。
- 所有定时器统一登记在 `p34Timers`，失败或结束时 `shutdown()` 统一 `Stop()` 所有定时器、取消搜索并关闭全部窗口；测试结束后断言 `timers.live() == 0` 与 `PostRun.Goroutines <= Base.Goroutines + 4`。`post_run` 样本在 `host.Run` 返回后采集，并确认三个常驻窗口句柄均不可见。

### 2.3 单轮全场景内容与百万/大文本释放条件

每轮完整全场景依次包含：

1. **多窗口异 DPI/主题**：`auxW` 切换 `96/120/144/168/192` DPI（`WM_DPICHANGED`）与亮暗 `SetTheme`，`mainW` 同步切换主题；随后恢复稳态 DPI/主题。
2. **临时窗口与窗口绑定搜索关闭取消**：每轮打开带原生 EDIT 与 `TextView` 的临时窗，设置独立 DPI（与主窗不同）并聚焦 EDIT、确认 EDIT 子窗真实存在并实际重绘；在临时窗上启动基于 `*widget.BoundedLogSource` 的后台 worker 搜索（查询串每行命中、`MaxMatches` 充足，保证关窗时 worker 处于扫描中），随即关闭临时窗；后续非阻塞确认 `Done()` 关闭、`ActiveWorkers == 0`，冻结 `CachedMatches` 并在下一轮询点确认旧缓存不再变化。
3. **EDIT 聚焦与原生卸载/重挂**：`auxW` 的 `mountEdit` 切 `false` 后同步重绘并验证 `FindWindowExW("EDIT")` 子窗数降为 0，再切 `true` 验证恢复为 1，聚焦子 EDIT 核对 `win32.Focus()` 属于 `auxW` 后还焦属主。
4. **模态开合**：`OpenModal` 后验证属主 `Enabled` 为假、模态已重绘且焦点在模态内，随后关闭并非阻塞等待 `Done()`，确认属主重新启用（`Modals` 计数）。
5. **百万行表格滚动与选区、全选与超限拒绝**：
   - 主表切到百万行数据源并跳到大偏移 `Offset`，同步重绘后记录本帧 `CellText` 调用数与行号范围：断言调用数恰为 `Visible * len(cols)`，且所有被读行严格落在 `[Offset, min(total, Offset+Visible))` 内（证明视口外无逐行绘制）。随后回到 200 行小数据源并复位 `Offset`/`Selected`。
   - 持久批处理夹具对百万行调用 `SelectAllCells`：`CellSelection.Size` 立即返回 `(1000000, 3)` 且 `CellText` 调用为 0（O(1) 选区不物化）；`TableBatchEditor.Fill` 返回 `errors.Is(err, widget.ErrBatchLimit)`，源 `ApplyTableBatch` 调用次数和 `CellText` 调用次数均不变。最后 `CellSelection.Clear()`。
6. **大文本搜索、取消、替换与稀疏导航**：
   - 在 UI 线程以有界 `StepSearchBatch` 驱动外部计数包装源：查询 A 先扫 3 批后 `CancelSearch`，再步进 4 批验证 `CachedMatches` 冻结不变且 `Searching=false`（`SearchCancels` 计数）。
   - 替换为不区分大小写查询 B 并分批跑完（每个 UI 轮次最多 16 批，轮次预算 2000 轮防卡死），核对 `CachedMatches == expectedQBCapped`（该值在夹具初始化时用独立参考 `TextView` 计算并与 `strings.ToLower`/`strings.Count` 计数相等交叉核对）。随后对 `MaxMatches=16` 的小缓存控制器做稀疏 `NextMatch`/`StepSearchBatch` 导航，核对 `CurrentMatch()` 字节区间合法。结束后 `ClearSearch`、`useBigLog=false` 并对小源调用 `SetSource` 复位。
7. **DiffView 替换与跳转**：换入 12,000 行大差异（含大量 hunk），`NextHunk` 12 次、`PrevHunk` 3 次并同步重绘（`DiffJumps += 15`）；再 `Reset` 回固定 24 行小差异，断言 `len(dv.Lines)` 与 `cap(dv.Lines)` 均为小切片长度（大切片后备数组不再被视图引用）、`HunkCount` 回到小数据 hunk 数。另对复用的 `BoundedLogSource` 追加 300 行后调用 `Reset()`，验证 `Len() == 0`（内部 `clear(ring)` 清空所有行字符串引用）。这是不依赖 `runtime.GC()` 的确定性大对象释放条件。
8. **隐藏超过回收期限再恢复（连续并发回收 worker）**：`rw` 在整个测量期背靠背执行 `Show → 前快照（仅此处做像素预言机，非每帧采样）→ Hide → 2300 ms 定时回调`；回调确认隐藏时长 ≥ 2 s 且窗口不可见，先记录回收中 GDI/内存样本再调用隐藏 `Snapshot` 做全帧 `bytes.Equal` 像素一致核对，并核对隐藏 `Snapshot` 前后进程 GDI 不增加（同一 UI 回调内原子测量，不受并发主循环干扰）。随后 `Show` 重绘、核对恢复首帧与隐藏前逐字节一致并记录恢复后样本，再立即进入下一回收周期。三次 `Snapshot` 均显式设置 `WM_ACTIVATE(WA_INACTIVE)`，保证多窗口焦点切换下 1 px 外边框（`Border`/`BorderStrong`）状态一致。为采样对齐配置，主循环在需要 `baseline`/`periodic`/`final` 样本时请求回收暂停，回收 worker 在最近周期边界（`rw` 已恢复可见、已重绘）停靠并完成采样后立即继续，无需空等。

## 3. 指标口径、采样与趋势判定

### 3.1 样本字段

测试向 stdout 流式输出一行一个的紧凑记录：`P34SAMPLE {json}` 与结束时的单条 `P34SUMMARY {json}`。每个样本字段如下：

| JSON 字段 | 含义 |
| --- | --- |
| `kind` | `sample`（稳态基线/周期/结束/清理后）、`reclaim`（回收各阶段）或 `minute`（每分钟进展记录）。 |
| `arch` | 运行时 `runtime.GOARCH`（脚本与测试双向核对）。 |
| `rel_ms` | 相对测试内起点 `t0` 的毫秒时间（单调时钟计算，校验非递减）。 |
| `stage` | `baseline`、`periodic`、`final`、`reclaim_before`、`reclaim_hidden`、`reclaim_restored`、`post_run` 或 `minute`。 |
| `round` | 当前有效测量期已完成全场景轮数（基线处为 0）。 |
| `minute` | 相对有效测量起点的分钟序号。 |
| `gdi`, `user` | `GetGuiResources` 读取的 GDI/USER 句柄数（≤0 视为读取失败）。 |
| `heap_alloc` | `runtime.ReadMemStats(&ms).HeapAlloc`（仅 Go 堆内已分配未回收字节，不是 Private Bytes）。 |
| `private_bytes` | `K32GetProcessMemoryInfo` 的 `PrivateUsage`（进程私有字节）。调用失败或返回 0 立即报错并使测试失败，绝不用 0 冒充成功。 |
| `working_set` | 同一结构返回的 `WorkingSetSize`（进程工作集，单列记录，不与 Private Bytes 或堆相加）。 |
| `goroutines` | `runtime.NumGoroutine()`。 |
| `dib_est` | 当前可见的常驻主窗 `mainW` 与 `auxW` 物理客户区宽×高×4 字节的算术估算（不调用 `Snapshot`，不把临时截图 RGBA 分配算作常驻 DIB；隐藏回收窗与临时窗口关闭后不计入该稳态指标）。 |
| `edit_children` | 该样本对应窗口上的原生 `EDIT` 子 HWND 计数。 |
| `cell_text_ops` / `text_reads` | 累计表格 `CellText` 调用量与累计日志 `At` 读取量（操作计数）。 |
| `diff_jumps` / `reclaims` | 累计 Diff hunk 跳转次数与已完成的有效测量期回收周期数。 |
| `config` | 采样时刻实测配置标签：主/副窗 DPI、亮暗标记、两窗原生 EDIT 子窗数与可见性、数据模式标志、表格 `Offset`/`Selected`、`TextView.Offset`、Diff 行数与 `Offset`、焦点是否回到主窗属主。 |

比较规则：

- `baseline`、全部 `periodic` 与 `final` 必须具有完全相同的 `config` 和 `edit_children`（且 `edit_children > 0`），否则报告校验判失败。所有 `reclaim` 行的同阶段 `config` 也必须彼此一致。
- `peak` 为记录样本序列上每个指标各自的峰值（逐项取最大，注明非同一时刻快照）；`net` 为 `final - baseline`。
- 采样频率：长跑默认 `sampleEvery = 5 s`（脚本短冒烟 `<1 min` 为 1 s，默认短测 1 s），在稳态对齐点取 `periodic` 样本；校验器强制相邻 `kind=="sample"` 行间隔 `max_sample_gap_ms <= 30000`（30 s 上限）。实测 1 分钟冒烟 `max_sample_gap_ms` 约 7.1–7.3 s（受单次周期边界停顿上界约束），远低于 30 s。
- 每分钟进展：独立精确到期定时器以 `measureStart + k*1min` 为到期点发 `kind="minute"` 样本（避免累计漂移），结束边界补一条收尾进展记录；相邻 `minute` 记录的 `round` 严格递增，校验记录数不少于请求分钟数下限，长跑每架构至少 30 轮。

### 3.2 严格禁止与趋势复核

- 严禁强制工作集整理（`EmptyWorkingSet`）、`debug.FreeOSMemory()` 或主动 `runtime.GC()` 美化曲线；本实现完全没有这些调用（`TestP34ReportValidationGo` 中也不调用 GC）。
- 单次 Private Bytes 或 HeapAlloc 波动不直接判泄漏；脚本/测试不设置无依据的固定 MB 通过阈值。报告按相同 `config` 的 `periodic` 样本分早/中/晚三段求均值，写入 `segments`（`early`/`mid`/`late` 的 `count`、`private_avg`、`heap_avg`）：
  - 当 `late.private_avg` 同时高于 `early` 与 `mid`、且 `final.private_bytes > baseline.private_bytes`、且（`late.heap_avg > early.heap_avg` 或 `final.heap_alloc > baseline.heap_alloc`）时，`memory_status = "needs_review"`；否则为 `"stable"`。
  - 两种状态的 `memory_note` 都写明早/中/晚样本数与均值、`final-baseline` 差值，并注明未做 GC/工作集整理、四类内存不相加，供交接报告如实引用。

## 4. 脚本用法、参数与超时/收敛

从 `framework/winui` 目录（或任意目录用完整路径）运行：

```powershell
# 正式验收：amd64 与 386 各独立进程顺序执行，预热后各 >= 30 分钟有效测量
.\scripts\stress-mixed.ps1 -Minutes 30 -Arch all -OutDir 'D:\Builds\WinUI\P32-P34-94a78b44\logs\P34\mixed-YYYYMMDD-HHmmss-fff'

# 单架构或指定工具链
.\scripts\stress-mixed.ps1 -Minutes 30 -Arch amd64 -OutDir <新目录> -GoExe <go.exe路径>

# 短时自测正例（支持小数分钟，仅用于开发自测，不得替代正式 30 分钟交付）
.\scripts\stress-mixed.ps1 -Minutes 0.12 -Arch all -OutDir <另一个全新目录>

# 只校验已有输出目录（不启动 go test，不依赖 Go 工具链）
.\scripts\stress-mixed.ps1 -ValidateOnly -ValidateDir <产物目录>
```

### 4.1 参数

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-Minutes` | `30` | `[double]`，正数；以 InvariantCulture 写入 `WINUI_P34_MIXED_MINUTES` 传给测试。 |
| `-Arch` | `all` | `all`（先 `amd64` 后 `386`，每架构独立进程顺序执行）或单架构 `amd64` / `386`。 |
| `-OutDir` | 空 | live 模式必填、模块与仓库外的**尚不存在的新目录**；任何已存在路径一律拒绝，绝不覆盖或批量删除。 |
| `-GoExe` | `go` | Go 可执行文件（通过 `Get-Command -CommandType Application` 解析）。 |
| `-ValidateOnly` / `-ValidateDir` | 关 / 空 | 只流式校验指定目录中的 `raw-<arch>.log`、`samples-<arch>.jsonl`、`summary-<arch>.json`，发现任何不合格项以非零码退出。 |

### 4.2 环境、超时与 Job 收敛

- 启动时保存进程级 `CGO_ENABLED`、`GOOS`、`GOARCH`、`GOTOOLCHAIN`、`GOWORK`、`WINUI_P34_MIXED_MINUTES`，在 `finally` 中逐一还原（原值为空则删除变量），因此通过 `&` 在调用方会话内调用或失败退出都不会污染调用方环境。脚本显式设置 `CGO_ENABLED=0`、`GOOS=windows`、`GOTOOLCHAIN=local`、`GOWORK=off` 与对应 `GOARCH`。
- 每架构运行参数：`go test -mod=readonly -count=1 -v -timeout=<ceil(Minutes*60)+180>s -run=^TestP34MixedResources$ ./uitest`。Go 测试二进制超时为请求有效分钟数 + 180 s（另含预热/回收停靠余量）；外层墙钟超时为 Go 超时 + 240 s（预留编译与隔离桌面创建开销）。
- 子进程由 `Start-Process` 启动并将 stdout、stderr 分别重定向到磁盘文件（由操作系统写入，不占脚本内存）。外层每 500 ms 检查 `HasExited` 与截止时间；超时执行 `taskkill.exe /PID <pid> /T /F` 收敛整棵进程树。`go test` 内部的测试二进制本身由 `RunChecks` 放入带 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` 的独立 Job 并在非交互桌面运行，正常结束或超时均收敛子进程树。
- PS5.1 兼容要点：立即缓存 `$p.Handle` 原生句柄再轮询 `HasExited`（否则 Windows PowerShell 5.1 下带重定向的 `ExitCode` 可能为 `$null`）；退出码为 `$null` 直接抛错判失败，绝不把未知退出码当作 0。
- 脚本只用英文/ASCII 字面量与数字配置标签写日志，不包含机器凭据、真实剪贴板内容或用户数据。

### 4.3 输出文件（每轮全新目录内）

| 文件 | 内容 |
| --- | --- |
| `raw-<arch>.log` | `go test -v` 完整标准输出（含所有 `P34SAMPLE`、`P34SUMMARY`、`--- PASS`、`ok` 行），按原始顺序保留。 |
| `stderr-<arch>.log` | 子进程标准错误输出。 |
| `samples-<arch>.jsonl` | 从 `P34SAMPLE` 流式抽取的逐行 JSON 时间序列（顺序与原始日志一致）。 |
| `samples-<arch>.csv` | 与 JSONL 同序的 CSV（带表头，字段为 §3.1 全部字段，`config` 含逗号时按 CSV 规则加引号转义）。 |
| `summary-<arch>.json` | Go `P34SUMMARY` 全部字段（`arch`、`effective_ns`、`effective_seconds`、`target_ns`、`completed_rounds`、`min_rounds`、`progress_steps`、`minute_records`、`samples`、`complete`、`baseline`、`peak`、`final`、`post_run`、`net`、`max_sample_gap_ms`、各覆盖计数、`segments`、`memory_status`、`memory_note` 等）加上脚本侧 `process_exit_code`、`timed_out`、`wall_seconds`、`started_at`、`finished_at`、`go_test_timeout_seconds`、`outer_timeout_seconds` 与各产物相对文件名。 |
| `summary.json` | 全部架构通过后的总清单：`complete: true`、`requested_minutes`、`arch_selection`、批次起止时间与 `arches` 数组（各架构完整汇总对象）。若任何架构失败则不会生成 `complete: true` 的 `summary.json`。 |

## 5. 报告校验与退出码契约

脚本退出码规则：成功结束时 `$LASTEXITCODE = 0` 并正常返回（`-File` 进程退出码 0）；任何异常进入外层 `catch` 时先置 `$global:LASTEXITCODE = 1` 再 `throw`，无论是 `powershell.exe -File`、PS7 `pwsh -File` 还是调用方会话内 `&` 调用，都得到非零退出码且不吞异常。

`Test-P34Artifacts`（live 结束后自动调用，`-ValidateOnly` 时直接对磁盘文件调用）流式读取原始日志与 JSONL，逐项拒绝以下情况：

1. 必需文件缺失、为空；`summary` 或 `arch` 字段缺失/与实际架构不符；`process_exit_code` 非 0 或缺失；`timed_out` 非 false；`wall_seconds < effective_seconds`。
2. 原始日志缺少唯一一条 `--- PASS: TestP34MixedResources (`、缺少包级 `PASS` 或 `ok  ` 行（截断/早退/进程被杀）、出现 `--- FAIL`/`FAIL` 行、`--- SKIP: TestP34MixedResources`、`no tests to run`、`panic:`、`P34SAMPLE_ERROR`/`P34SUMMARY_ERROR`。
3. `P34SUMMARY` 行数不为 1；`summary-<arch>.json` 与原始日志内 `P34SUMMARY` 核心计数不一致（防止只改汇总文件伪造通过）；原始日志 `P34SAMPLE` 行数、JSONL 行数与 `summary.samples` 三者不相等，或逐行比对发现 JSONL 与原始样本内容不符。
4. 任一样本 `arch` 不符、`gdi/user/heap_alloc/goroutines` 非正、`private_bytes == 0`、`rel_ms < 0` 或 `rel_ms` 出现倒退、`dib_est < 0`、`kind` 未知。
5. 缺少必需阶段（`baseline`、`periodic`、`final`、`reclaim_before`、`reclaim_hidden`、`reclaim_restored`、`post_run`）或 `baseline`/`final`/`post_run` 不唯一；`baseline`/`final` 配置标签或 EDIT 子窗数不一致；任一 `periodic` 不是稳态配置；汇总 `baseline/final/post_run` 句柄数与样本行不一致。
6. 预热后同状态 `final.gdi > baseline.gdi` 或 `final.user > baseline.user`；`net` 与 `final-baseline` 不一致。
7. `periodic` 样本不足（或长跑少于 60 个）；相邻稳态样本最大间隔 `> 30000 ms` 或与汇总 `max_sample_gap_ms` 不一致。
8. `effective_ns` 小于 `target_ns` 或 `requested_minutes*60e9`（容差 1 µs 浮点舍入）、`effective_seconds` 与 `effective_ns` 不一致；完整轮数小于 `min_rounds` 或长跑不足 30 轮；`minute` 进展记录数少于请求的完整分钟数、汇总计数不符或相邻记录轮次未严格递增。`final` 和 `post_run` 的轮数必须与汇总相同，基线至终点的时间跨度须覆盖有效时长。
9. 回收阶段计数关系不一致（完成的恢复周期数等于汇总 `reclaims`，结束前最多允许一个在途周期差一）；场景覆盖计数（模态、回收、关窗取消、批量拒绝、搜索取消、文本完成、表格检查、Diff 跳转）缺失或为 0，或长跑覆盖量过低；`memory_status` 非法或 `memory_note` 为空；收尾 `goroutines` 超过基线 +4。

10. 若目录中存在批次清单 `summary.json`，其完成标志、请求架构、架构列表与分架构报告必须一致。`-Arch all` 必须同时包含 `amd64` 和 `386` 的完整结果。

## 6. 复核与已知未覆盖范围

正式交付应在模块外新目录依次完成并保留退出码与原始日志：

1. 定向测试：`go test -mod=readonly -count=1 -v -run '^(TestP34|TestP17ResourceStress|TestP17IdleReclaimDeadlineAndRestore)' ./uitest`（分别设 `GOARCH=amd64`、`386`，核对所有 `TestP34*` 与两个 P17 测试均 `PASS` 且无 `SKIP`）。
2. 基准：`go test -mod=readonly -count=1 -run '^$' -bench '^BenchmarkP34' -benchmem -benchtime=300ms ./uitest`。
3. P17 双架构 1,000 轮：`.\scripts\stress-resources.ps1 -Rounds 1000 -Arch all`（脚本保持原样复用，不改阈值）。
4. P34 双架构各 30 分钟：`.\scripts\stress-mixed.ps1 -Minutes 30 -Arch all -OutDir <全新目录>`。两架构长跑总耗时预计一小时以上；长跑期间不要在同机并行跑额外大型性能基准。
5. 框架与主仓门禁：从模块根运行 `.\scripts\test-winui.ps1`；回到仓库根运行 `go vet ./...`。

自动化结论**不包含**以下需专用人工/实机环境复核的项目：实机 Win7 真机表现（本机仅验证了 Windows PowerShell 5.1 解析与执行脚本）、物理多显示器跨屏 DPI 切换、真实输入法（IME）交互式候选窗、RDP 会话重定向、以及任何真实数据库/SSH/API/外部服务连接。
