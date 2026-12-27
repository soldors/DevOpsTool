# OpsTool 长时间运行 / 高频开关资源回收压测

入口：`cmd/opstool/longrun_stress_windows_test.go::TestLongRunResourceStress`（默认跳过，`OPSTOOL_LONGRUN_STRESS=1` opt-in）。
一键脚本：`scripts/stress-longrun.ps1`。**只在一次性测试机/桌面会话运行**；默认的离线 `go test ./...` 完全不受影响。

## 1. 一条命令

```powershell
# 仓库根。默认每阶段 5 秒，预热 2 秒，总计约 17 秒；输出在 .cache\longrun-stress\
.\scripts\stress-longrun.ps1

# 快速校准（每阶段 1 秒）：
.\scripts\stress-longrun.ps1 -Seconds 1 -WarmupMs 2000 -OutDir D:\Codes\DevOpsTool\.cache\longrun-stress-smoke
```

脚本设置以下环境变量并跑 `go test -count=1 -v -run '^TestLongRunResourceStress$' ./cmd/opstool -timeout 600s`：

| 环境变量 | 默认 | 说明 |
|---|---:|---|
| `OPSTOOL_LONGRUN_STRESS` | — | 必须显式 `1`，否则测试 `t.Skip` |
| `OPSTOOL_LONGRUN_SECONDS` | 5 | 每个压力阶段的秒数 |
| `OPSTOOL_LONGRUN_WARMUP_MS` | 2000 | 预热毫秒；预热读数不进基线与判定 |
| `OPSTOOL_LONGRUN_RING_CAP` | 10000 | 环形缓冲条目上限（与生产默认一致） |
| `OPSTOOL_LONGRUN_RING_BYTES` | 4194304 | 默认 4 MiB 便于短窗触发字节裁剪；生产默认 64 MiB 只改变触发频率，逻辑相同 |
| `OPSTOOL_LONGRUN_REPORT` | out\longrun-report.json | JSON 报告 |
| `OPSTOOL_LONGRUN_CPUPROFILE` | out\longrun-cpu.pprof | pprof CPU |
| `OPSTOOL_LONGRUN_MEMPROFILE` | out\longrun-heap.pprof | pprof heap（结束时 `WriteHeapProfile`） |

## 2. 压测负载（每阶段 `SECONDS` 秒）

| 阶段 | 模拟 | 做的操作 |
|---|---|---|
| `event-ring` | 高频事件灌入 | 4 个生产者并发 `tracer.Ring.Append` 预建事件（SQL 约 2.2 KiB），直到时限；观察 `Len/Total/SQLBytes/EvictedByBytes` |
| `switch-tabs` | 反复切换模块/标签 | 按 `moduleOrder` 循环 `switchModule` + `paintFrame(1280×800)`；每到一个 SQL 模块在 2 个 SQL 会话标签间切换并重绘 |
| `modal-editor` | 反复开关模态框/编辑器 | 循环 open→close：连接对话框、SSH 主机表单、API 网络/TLS 弹窗、API 环境变量批量弹窗；每第 5 次 `newSession()`→`closeSession()` 增删 SQL 编辑器标签，`pumpMessages()` |

正式压力前做 `WARMUP_MS` 的同类预热（丢弃结果），然后 `runtime.GC()` + `debug.FreeOSMemory()` 取 `baseline`，所以首次窗口类/UIA 缓存不会算泄漏。

每个阶段记录：`ops`、`seconds`、`throughputPerSec`、`allocBytes`、`bytesPerOp`（`runtime.MemStats.TotalAlloc` 增量 ÷ ops）、
`heapBefore/heapAfter`、`gdiStart/gdiEnd/gdiPeak`、`userStart/userEnd/userPeak`（10ms 采样 peak watermark）、
`workingSetBefore/After`、`goroutinesEnd`。阶段结束 `pumpMessages()+GC+FreeOSMemory` 读最终值。

## 3. 判定阈值（脚本自动判定，任一 FAIL 则 `LONGRUN_VERDICT=FAIL` 且 go test exit 1）

以 `baseline`（预热后、GC 后）为 B：

| 指标 | 通过（PASS） | 疑似（人工复测） | 失败（FAIL，脚本判定） |
|---|---:|---:|---:|
| 最终 GDI 水位 − B.gdi | ≤ 2 | 3–8 | > 8 |
| 最终 USER 水位 − B.user | ≤ 8 | 9–16 | > 16 |
| GC 后 HeapAlloc | ≤ `max(B.heap+16MiB, B.heap×1.25)` | 刚超过阈值的 1–2 倍 | > 2× 阈值（脚本等价：仍同时 `>B+16MiB` 与 `>B×1.25`） |
| 结束时 goroutine | ≤ B.goroutines+4 | +5–8 | > 8 |
| 环形缓冲 | `0<Len≤cap` 且 `SQLBytes≤maxBytes` 且 `Total>Len` 且 `EvictedByBytes>0` | — | 任一不成立 |
| 吞吐 / B/op | 对比同机上一次 PASS 报告，吞吐 ≥0.7× 且 B/op ≤1.5× | 0.5–0.7× / 1.5–3× | <0.5× 或 >3×，或连续 3 次下行 |

- `gdiPeak`/`userPeak` 是阶段内瞬态高水位，可以高于 baseline（开模态/绘大量控件必然用句柄）；**看最终回落**。
  若最终值不回落，或者连续两个等长观察窗的最终值仍在上升，按泄漏处理。
- 基准/吞吐不是跨机绝对门槛：吞吐主要看同机 `baseline`（本次读入的 `longrun-report.json`）的回归对比。
- 内存看 **GC 后 HeapAlloc** 和 goroutine；`TotalAlloc` 大只是分配速率/GC压力，不等于泄漏（见第 6 节）。
- 自动判定失败时：看报告逐项 `checks.*`、`t.Log` 的 `LONGRUN CHECK ...`，保留 `cpu.pprof`/`heap.pprof`/`log`。

### 短窗校准实测（修复前，Windows 11 amd64，i7-12700H，`-Seconds 1`）

```text
baseline: GDI=112 USER=37 HeapAlloc=3,690,936 B WS=44,056,576 B gor=4
event-ring  ops=5824  sec=1.050  throughput=5545/s  alloc=7,442,054,656 B (1,277,825 B/op) heap 4.16M->6.30M  GDI 112->112 peak112  USER 37->39 peak39
switch-tabs ops=176   sec=1.012  throughput=174/s   alloc=11,596,704 B    (65,890 B/op)     heap 6.32M->4.62M GDI 112->112 peak113  USER 39->39 peak39
modal-editor ops=36   sec=1.006  throughput=35.8/s  alloc=32,790,336 B    (910,843 B/op)    heap 4.63M->7.51M   GDI 112->112 peak117  USER 39->39 peak49
final:    GDI=112 USER=39 HeapAlloc=3,638,752 B WS=39,120,896 B gor=4   VERDICT=PASS
ring:     cap=10000 len=1638 total=5824 sqlBytes=4193280 max=4194304 evictedByBytes=4186
```

`len=1638<cap` 是 `SQLBytes` 达到 4 MiB 软上限后**字节裁剪**（`evictedByBytes=4186`）的预期结果，不是容量没填满。
这组短窗数据只作可复现参考；正式长跑用 `-Seconds 5` 或更大、同机对比。

> 当前短窗已暴露一个**分配热点（不是泄漏）**：`event-ring` 达到字节软上限后 `enforceSQLByteLimitLocked`
> 每次 `Append` 都重新 make 保留切片（约 1.2 MB/op、6 GB/s 分配、吞吐 ~5k/s），是后续优化项。
> 压测把它如实计到 `bytesPerOp`，用 `-alloc_space` pprof 可直接定位到 `Ring.Append`。
> 处理建议是单独评审字节裁剪的批量腾挪策略，不建议在压测里降低 ringBytes 掩盖。

### 修复后复验：`Ring` 字节上限 O(1) 原地弹出

`internal/adapters/tracer/ring.go` 已改为 `items/start/count` 三字段环形槽：
字节淘汰只清零最旧槽位并推进 `start`，不重建切片。

```text
BenchmarkRingAppendByteLimitSteady（同机、maxBytes=4MiB、payload=2560B）
  修复前: 555462 ns/op   1777680 B/op   2 allocs/op
  修复后:      86.56 ns/op         0 B/op   0 allocs/op

stress-longrun.ps1 -Seconds 5 -WarmupMs 2000
  event-ring: 46,157,056 ops / 5.008s = 9,216,789 ops/s，alloc 1,033,488 B（0.022 B/op）
  （修复前: 5,545 ops/s，1,277,825 B/op）
  final GDI 112→112，USER 33→37，Heap 3,652,112→3,617,160，goroutine 4→4，VERDICT=PASS
  ring: len=1638 cap=10000 sqlBytes=4193280 maxBytes=4194304 evictedByBytes=46155418
```

事件环稳态吞吐提升约 1600×、单条分配从 1.28MB/op 降到接近 0；其余 `switch-tabs`/`modal-editor` 的分配与句柄水位不变。

## 4. PowerShell 系统计数（不依赖 Go 进程内统计）

在 OpsTool 进程运行时看 GDI/USER 句柄与内存（`Get-Process` 自带 `.HandleCount` 是内核句柄，不是 GDI/USER，别混淆）：

```powershell
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class OpsToolGuiRes {
  [DllImport("user32.dll", SetLastError=true)]
  public static extern uint GetGuiResources(IntPtr hProcess, uint uiFlags);
}
'@
$p = Get-Process OpsTool-Demo-x64 -ErrorAction Stop
1..60 | ForEach-Object {
  [pscustomobject]@{
    t = Get-Date -Format o
    gdi = [OpsToolGuiRes]::GetGuiResources($p.Handle, 0)  # GR_GDIOBJECTS
    user = [OpsToolGuiRes]::GetGuiResources($p.Handle, 1) # GR_USEROBJECTS
    wsMB = [math]::Round($p.WorkingSet64/1MB)
    privMB = [math]::Round($p.PrivateMemorySize64/1MB)
    threads = $p.Threads.Count
    kernelHandles = $p.HandleCount
  }
  Start-Sleep -Seconds 5
}
```

把输出存 CSV：在循环里 `... | Export-Csv -NoTypeInformation -Append D:\tmp\handle-watermark.csv`；看 `gdi`/`user` 是否最终回落到首值±(2/8)内。
另外 `Get-Process -Id $pid | Select-Object PM,WS,CPU` 的 `WS`/`PrivateMemorySize64` 只看趋势；泄漏判据仍看 GC 后 HeapAlloc。

## 5. pprof / Go 观测命令

```powershell
# 脚本跑完后（$out = -OutDir，默认 .cache\longrun-stress）
$out = 'D:\Codes\DevOpsTool\.cache\longrun-stress'
go tool pprof -top -nodecount=30 "$out\longrun-cpu.pprof"
go tool pprof -top -alloc_space -nodecount=30 "$out\longrun-heap.pprof"
go tool pprof -sample_index=inuse_space -top -nodecount=30 "$out\longrun-heap.pprof"
go tool pprof -list='Ring.Append|enforceSQLByteLimitLocked' "$out\longrun-heap.pprof"
go tool pprof -web "$out\longrun-cpu.pprof"   # 需 graphviz；没有就用 -top

# 已有 benchmark 的轻量横向基准（不启完整压测）
go test -run '^$' -bench 'BenchmarkRingAppendSteady|BenchmarkRingSnapshot10K' -benchmem ./internal/adapters/tracer
```

`alloc_objects` 看谁在分配，`inuse_space` 看 GC 后仍存活；`-diff_base` 可比较优化前后两份 heap pprof。
每阶段 `LONGRUN` 行可直接 `Select-String 'LONGRUN (event|switch|modal|baseline|CHECK)' | Tee-Object` 存日志。

## 6. 复现步骤

1. `git status --short` 确认干净；关掉其它桌面程序/只开一个 OpsTool。`$env:CGO_ENABLED='0'`。
2. `.\scripts\stress-longrun.ps1 -Seconds 5 -WarmupMs 2000 -OutDir D:\Codes\DevOpsTool\.cache\longrun-stress`
   → 等约 17 秒，确认输出 `LONGRUN_VERDICT=PASS`、`go test ... PASS`。
3. 看 `longrun-report.json` 的 `checks` 与 `phases`：
   - 先看 `checks` 哪项 false；再找对应阶段的 `gdiDelta/userDelta/heapDelta/goroutineDelta`。
   - 若 `ring_bounded/ring_trim` false：看 ring 的 `len cap sqlBytes maxBytes total evictedByBytes`，确认 cap/max 没被 unintentionally 设 0 或极大；正常应 `len≤cap`、`sql≤max`、`total>len`、`evicted>0`。
4. 失败复现：保留 `longrun.log`、report、cpu/heap profile；用同一环境连跑 3 次，若最终 GDI/USER 每次同比上涨（不是只第一次涨后稳定）→ 真泄漏。
   若不稳，用更小 `-Seconds 1` 校准；再看 `gdiPeak/userPeak` 是否只是瞬时（modal 打开时高，关闭后回落）。
5. 需要看真实进程计数时用第 4 节 Powershell 循环（5s 一次），或直接把 `-Seconds` 加到 60：脚本 log 每阶段会输出 start/end/peak 水位。
6. 跑完清理：`Remove-Item Env:OPSTOOL_LONGRUN_*`；`.cache\longrun-stress` 可整体删；没有遗留子进程（压测为 `go test` 进程内，结束即退出）。
   如果中途 Ctrl-C：先确认没有残留 `opstool.test.exe`（`Get-Process opstool.test`），再删 out 目录。

## 7. 已知边界

- 这是 Windows GDI 绘制路径的压测；`GOOS=windows` 必需。`-race` 会放大分配/吞吐，不是本压力基线，不与 `go test -race` 混测。
- `longrun_stress` 的吞吐受桌面负载/DPI/GDI 缓存影响，只适合同机同一会话比较；不能拿绝对值当跨机 SLA。
- `gdiPeak`/`userPeak` 是 10ms 采样可能漏极短峰；泄漏判定以阶段末尾经过 `pumpMessages+GC` 的 `final` 为准。
- 本 harness 未改产品行为，只做观测；如临界值失败请按第 5 节 pprof 定位，勿靠放宽阈值。
