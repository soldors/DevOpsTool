# P23 资源归因与复验

对照基线为 `fafc4854`。Windows、Go 1.26.1、CGO 关闭，使用隔离桌面。全套测试退出时的进程计数同时包含尚可达缓存、运行时和系统对象。只有相同状态下多次重复仍增长，且能定位到创建和销毁路径，才按泄漏处理。

## 复现

在仓库根目录执行。每次使用新的输出目录，目录会包含参与编译的测试源码副本，按源码权限保管。

~~~powershell
$env:CGO_ENABLED = '0'
$env:GOWORK = 'off'
$out = Join-Path $env:TEMP ('ops-gdi-' + [guid]::NewGuid().ToString('N'))
.\scripts\p23-resources.ps1 -OutDir $out -Run '^(TestD24FontFallbackNonZero|TestD51FontAndIconAnchors|TestWMDPIChangedUsesMessageDPI|TestP19ScopeFilterThemesDPIAndHandles|TestTooltipDamagePropagatesOutsideIconRect)$' -Count 3
if ($LASTEXITCODE) { throw 'attribution failed' }
Import-Csv "$out\deltas.csv" | Format-Table test,gdi,user,private_delta,heap_delta
.\scripts\run-test-hidden.ps1 -run '^TestP23FixtureResources$'
~~~

脚本为常规单行声明的顶级测试生成临时 Go overlay，串行运行并在测试自身清理之后采样。跳过由其他用例直接调用的同名函数。按进程、时间和阶段查看 samples.csv，deltas.csv 仅配对同一进程内的进入与离开。跨用例共享缓存、延迟释放、子测试和异步消息会让相邻样本互相影响。对于可疑增量，单独指定一个测试，重复至少三次，丢开首次初始化读数再复查。默认构建无需 overlay。

## 已确认的测试夹具问题

| 代表用例 | 修复前重复净增 GDI | 修复后 | 处理 |
|---|---:|---:|---|
| TestD24FontFallbackNonZero / TestD51FontAndIconAnchors | 8 / 6 | 0 / 0 | 释放自行创建的探测字体 |
| TestWMDPIChangedUsesMessageDPI / TestP19ScopeFilterThemesDPIAndHandles | 20 / 20 | 0 / 0 | 清理时读取已替换的 painter |
| TestLocalOracleRunLifecycle / TestN08G227WaitFailCancelDistinction | 20 / 20 | 0 / 0 | 补齐离屏窗口清理 |
| TestModalCloseKeepsMainForeground | 2 | 0 | 能力探测跳过前仍会关闭弹窗 |
| TestTooltipDamagePropagatesOutsideIconRect | 2 | 0 | 释放第二个窗口实际使用的绘制缓冲 |
| TestSSHP2GroupEnvSemanticMappingAndTabStatus | 2 | 0 | 回收窗口持有的 SSH 字体 |
| TestModalFramesGDIStressAllKinds | 2 | 0 | 统一清理画刷和字体 |

独立绘制和弹窗夹具还需恢复 DC 原选中对象后再删除自有位图。离屏设置、SQL 预览没有正常关闭消息，由 p17ReleaseWindowGDI 在没有原生窗口时回收。保留生产代码正常的缓存和回收节奏。共享 TestUISpecGate 夹具在单独重复时测得布局子组 +12、句柄子组 +2。集成时在创建窗口的线程清理完整夹具，比较十轮开关前后的稳定读数。双架构各重复三次，门禁内部 GDI 每次均为 92→92，整个顶层测试的进入和离开增量均为 +4、0、0，USER 均为零增长。单个测试的 USER 偶发 +1 在下一轮未复现，保留观测。

## 读数

初始全量 PID 148828 退出 GDI 259，USER 43。首轮生命周期修正后的常规全量 PID 151204 为 87、7，后续归因全量 PID 148740 为 99、38。不同运行的峰值、终值不能直接相减作为已修复的对象数。剩余绝对值未全部归因。

| 预热后场景 | GDI 基线 / 峰值 / 最终 | USER 基线 / 最终 | 结束时堆 / DIB 估算 / 私有字节 | goroutine |
|---|---|---|---|---|
| P23 夹具 30 轮 amd64 | 48 / 48 / 48 | 37 / 37 | 3522976 / 未单计 / 68259840 | 2 |
| P23 夹具 30 轮 386 | 43 / 43 / 43 | 36 / 36 | 2461112 / 未单计 / 55730176 | 2 |
| WinUI 1000 轮 amd64 | 61 / 61 / 59 | 46 / 44 | 2626440 / 1929600 / 64708608 | 2 |
| WinUI 1000 轮 386 | 54 / 54 / 54 | 44 / 43 | 2915560 / 1929600 / 54640640 | 2 |

386 的 TestP14WindowIdleReclaimDelayed 覆盖 1920×1080 DIB 和至少 30000000 字节的临时位图，隐藏到期后主缓冲为空、临时缓冲为 0，隐藏截图没有保留第二份缓冲。TestP17IdleReclaimDeadlineAndRestore 的隐藏前、隐藏后、隐藏快照后、恢复后 GDI 依次为 48、44、44、48，画面一致。最小化取消与恢复另由根模块 TestMinimize 系列覆盖。以上结果不能推断真实 Win7、多屏或 RDP 的驱动行为。
