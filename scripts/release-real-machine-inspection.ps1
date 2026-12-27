[CmdletBinding()]
param(
    [string]$DistDir = 'D:\Codes\DevOpsTool\dist',
    [string]$OutDir = '',
    [switch]$PreflightOnly,
    [switch]$AutoOnly,
    [switch]$GuideOnly,
    [switch]$SkipHashCheck,
    [int]$SmokeTimeoutSec = 120
)

$ErrorActionPreference = 'Stop'
$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$repoRoot = Split-Path -Parent $PSScriptRoot
if ([string]::IsNullOrWhiteSpace($OutDir)) {
    $OutDir = Join-Path $repoRoot "reports\release-real-machine\$stamp"
}
$outFull = [System.IO.Path]::GetFullPath($OutDir)
$logDir = Join-Path $outFull 'logs'
New-Item -ItemType Directory -Force -Path $logDir | Out-Null
$logPath = Join-Path $outFull 'preflight.log'
$script:Failures = New-Object System.Collections.Generic.List[string]
$script:Rows = New-Object System.Collections.Generic.List[object]

function Write-Log([string]$text) {
    Write-Host $text
    Add-Content -LiteralPath $logPath -Value $text -Encoding UTF8
}

if (-not ('OpsToolRmGuiRes' -as [type])) {
    Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class OpsToolRmGuiRes {
    [DllImport("user32.dll", SetLastError=true)]
    public static extern uint GetGuiResources(IntPtr hProcess, uint uiFlags);
}
'@
}
function Get-GuiWaterline {
    $p = Get-Process -Id $PID
    return [pscustomobject]@{
        GDI = [int][OpsToolRmGuiRes]::GetGuiResources($p.Handle, 0)
        USER = [int][OpsToolRmGuiRes]::GetGuiResources($p.Handle, 1)
    }
}
function Add-Failure([string]$why) { $script:Failures.Add($why) | Out-Null }

function Invoke-Captured {
    param([string]$Exe, [string[]]$Arguments, [string]$Tag, [int]$TimeoutSec)
    $outFile = Join-Path $logDir "$Tag.out.txt"
    $errFile = Join-Path $logDir "$Tag.err.txt"
    Remove-Item -LiteralPath $outFile, $errFile -ErrorAction SilentlyContinue
    $sw = [System.Diagnostics.Stopwatch]::StartNew()
    $proc = Start-Process -FilePath $Exe -ArgumentList $Arguments -PassThru -WindowStyle Hidden `
        -RedirectStandardOutput $outFile -RedirectStandardError $errFile
    $finished = $proc.WaitForExit($TimeoutSec * 1000)
    if (-not $finished) { try { $proc.Kill() } catch {}; $code = -99 }
    else { $code = $proc.ExitCode }
    $sw.Stop()
    $outText = if (Test-Path $outFile) { Get-Content -LiteralPath $outFile -Raw } else { '' }
    $errText = if (Test-Path $errFile) { Get-Content -LiteralPath $errFile -Raw } else { '' }
    return [pscustomobject]@{
        Exe = $Exe; Tag = $Tag; Args = ($Arguments -join ' '); Exit = $code
        TimedOut = (-not $finished); DurationMs = [int]$sw.ElapsedMilliseconds
        Output = $outText; Error = $errText; OutFile = $outFile; ErrFile = $errFile
    }
}

# ---------------------------------------------------------------------------
# A0  preflight
# ---------------------------------------------------------------------------
$exe64 = Join-Path $DistDir 'OpsTool-Demo-x64.exe'
$exe86 = Join-Path $DistDir 'OpsTool-Demo-x86.exe'
$revFile = Join-Path $DistDir 'REVISION.txt'
$sumFile = Join-Path $DistDir 'SHA256SUMS.txt'

Write-Log "=== OpsTool 发布前实机巡检 preflight $stamp ==="
Write-Log "DIST=$DistDir OUT=$outFull"
foreach ($need in @($exe64, $exe86, $revFile, $sumFile)) {
    if (-not (Test-Path -LiteralPath $need)) { Add-Failure "missing $need" }
}
$rev = if (Test-Path $revFile) { (Get-Content -LiteralPath $revFile -Raw).Trim() } else { '' }
Write-Log "REVISION=$rev"
if ($rev -notmatch '^[0-9a-fA-F]{40}$') { Add-Failure "REVISION.txt is not 40 hex: $rev" }

$manifest = @{}
if (Test-Path $sumFile) {
    foreach ($line in Get-Content -LiteralPath $sumFile) {
        if ($line -match '^([0-9A-Fa-f]{64})\s+\*?(.+?)\s*$') {
            $manifest[$Matches[2].Trim()] = $Matches[1].ToUpperInvariant()
        }
    }
}
foreach ($pair in @(@('OpsTool-Demo-x64.exe', $exe64), @('OpsTool-Demo-x86.exe', $exe86))) {
    $name = $pair[0]; $file = $pair[1]
    if (Test-Path -LiteralPath $file) {
        $actual = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash.ToUpperInvariant()
        $expected = if ($manifest.ContainsKey($name)) { $manifest[$name] } else { '' }
        $ok = ($actual -eq $expected)
        Write-Log ("SHA256 {0}: actual={1} manifest={2} {3}" -f $name, $actual, $expected, $(if ($ok) {'MATCH'} else {'MISMATCH'}))
        if (-not $SkipHashCheck -and -not $ok) { Add-Failure "SHA256 mismatch $name (actual $actual manifest $expected)" }
    }
}
$precheckOk = ($script:Failures.Count -eq 0)
if ($precheckOk) {
    if ($SkipHashCheck) { Write-Log 'PREFLIGHT PASS (HASH CHECK SKIPPED: diagnostic only, cannot sign off)' }
    else { Write-Log 'PREFLIGHT PASS' }
} else {
    Write-Log 'PREFLIGHT FAIL'
    foreach ($f in $script:Failures) { Write-Log "  - $f" }
    Write-Log 'STOP: 不要继续实机验收。重新打包/刷新 SHA256SUMS 后再跑。'
}
if ($PreflightOnly) { if ($precheckOk) { exit 0 } else { exit 1 } }
if (-not $precheckOk -and -not $SkipHashCheck) { exit 1 }

# ---------------------------------------------------------------------------
# E1  automatic dual-architecture smoke
# ---------------------------------------------------------------------------
$auto = @()
if (-not $GuideOnly) {
    $cases = @(
        @{ Id='E1-x64-version'; Exe=$exe64; Args=@('-version'); Need=@('OpsTool v0.9.0') },
        @{ Id='E1-x64-smoke'; Exe=$exe64; Args=@('-smoke','-render','gdi'); Need=@('PASS SQL completion','PASS Win32 GDI') },
        @{ Id='E1-x64-workspace'; Exe=$exe64; Args=@('-workspace-check'); Need=@('PASS workspace access and isolated live startup') },
        @{ Id='E1-x86-version'; Exe=$exe86; Args=@('-version'); Need=@('OpsTool v0.9.0') },
        @{ Id='E1-x86-smoke'; Exe=$exe86; Args=@('-smoke','-render','gdi'); Need=@('PASS SQL completion','PASS Win32 GDI') },
        @{ Id='E1-x86-workspace'; Exe=$exe86; Args=@('-workspace-check'); Need=@('PASS workspace access and isolated live startup') }
    )
    foreach ($c in $cases) {
        $r = Invoke-Captured -Exe $c.Exe -Arguments $c.Args -Tag $c.Id -TimeoutSec $SmokeTimeoutSec
        $missing = @($c.Need | Where-Object { $r.Output -notmatch [regex]::Escape($_) })
        $ok = ($r.Exit -eq 0) -and (-not $r.TimedOut) -and ($missing.Count -eq 0)
        $detail = "exit=$($r.Exit) ms=$($r.DurationMs) " + $(if ($ok) {'PASS'} else {'FAIL missing=' + ($missing -join ',')})
        Write-Log ("$($c.Id): $detail")
        if (-not $ok) { Add-Failure "$($c.Id) $detail" }
        $auto += [pscustomobject]@{Id=$c.Id; Exit=$r.Exit; TimedOut=$r.TimedOut; DurationMs=$r.DurationMs; OK=$ok; Detail=$detail; OutFile=$r.OutFile; ErrFile=$r.ErrFile}
        $script:Rows.Add([pscustomobject]@{Id=$c.Id; Scenario='E1 双架构 startup smoke'; Result=$(if($ok){'PASS'}else{'FAIL'}); Seconds=[math]::Round($r.DurationMs/1000.0,2); Evidence=$c.Id; Note=$detail}) | Out-Null
    }
    $left = @(Get-Process -Name 'OpsTool-Demo-*' -ErrorAction SilentlyContinue)
    if ($left.Count -gt 0) { Add-Failure "auto smoke left $($left.Count) process(es)"; Write-Log "LEFTOVER PROCESSES: $($left.Id -join ',')" } else { Write-Log 'auto smoke process residue: none' }
}
if ($AutoOnly) { Write-Log "AUTO_RESULT=$($(if ($script:Failures.Count -eq 0) {'PASS'} else {'FAIL'}))"; exit $(if ($script:Failures.Count -eq 0){0}else{1}) }

# ---------------------------------------------------------------------------
# Manual scenario guide / records (default interactive)
# ---------------------------------------------------------------------------
$manual = @(
    @{ Id='A1'; Budget=120; Title='跨屏与缩放切换';
       Steps='把窗口拖到另屏(100%↔150%)/Win+Shift+LeftRight/最大化还原；系统缩放 100→125→150→200→100（或 -forcedpi 120/144/192 启动）；Ctrl+F 查找条、连接/设置弹窗、六模块各点一遍、拖分隔条/滚结果。';
       Expect='DPI 即时跟随无重启；顶栏/状态栏/侧栏(268/208逻辑宽)无裁切黑边；命中区跟所见一致；字体不回到宋体；-paintprobe: RESULT=PASS + gdi-handles delta=0。';
       Watch='顶栏/窗口控制、六模块侧栏与分割线、SQL 查找条浮窗、结果网格列头、连接/设置弹窗、字体。日志: -paintprobe/-keyboardprobe stdout；句柄: GetGuiResources(GDI/USER) 前后回到基线±2/±8。' },
    @{ Id='B1'; Budget=120; Title='中英文 IME 组合/取消';
       Steps='中文输入法在 SQL 编辑器打拼音选词(如 SELECT 订单编号 FROM 订单表)；Ctrl+F 查找条中组合后按 Esc（应只取消候选，查找条仍开、原查询不变）；API URL/响应查找/对象搜索重复；组合一半 Alt+Tab、切模块。';
       Expect='候选在光标下方(不是鼠标旁)；提交不重/不漏/不乱码；Esc 只取消组合不关查找条/不写未提交拼音；切窗切模块无幽灵候选；-keyboardprobe RESULT=PASS 且 blank_labels=0。';
       Watch='SQL编辑器/CJK光标对齐、sql-find-input、API URL、api-resp-find、sql-obj-search、SSH终端输入。日志: -keyboardprobe stdout、Application Error 无。句柄: 10 次组合→取消后 GDI/USER delta≤2/≤8；history.jsonl 无输入内容。' },
    @{ Id='C1'; Budget=120; Title='RDP/远控剪贴板争用';
       Steps='RDP/远控两端勾选剪贴板共享；Set-Clipboard 哨兵→结果表选中一行 Ctrl+C→Get-Clipboard -Raw 对拍→记事本粘贴。另开 PowerShell 用 ClipHold(OpenClipboard 1500ms) 持锁→立即点复制 3 次→释放→成功重试；远控端改中文/长文本后再粘贴。';
       Expect='成功回读逐字一致；争用 ≤1s 给失败 toast(复制失败：剪贴板被占用/无法写入剪贴板,请重试)不冻结不崩溃不假成功；释放后重试成功。';
       Watch='SQL结果区复制、API cURL/诊断/响应复制、审计摘要、SSH终端粘贴、API body批量粘贴。日志: Get-Clipboard 对拍/console 无异常。句柄: 20 次成功/失败复制后 GDI/USER delta≤2/≤8。' },
    @{ Id='D1'; Budget=120; Title='断网 → 重连';
       Steps='连授权的测试 SSH，echo begin；管理员执行 Disable-NetAdapter -Name <TEST_NIC> 8 秒后 Enable；看状态 1–3 次自动重连（间隔1.5s）→echo after；同时发一个会超时/不可达的 API 请求→取消→重试；断网期间新 SQL 连接。';
       Expect='提示 连接意外中断，正在自动重连（1/3）…，不重放旧输入、新代次后旧迟到行不落屏，可恢复；主动断开/认证失败/指纹变化不自动重连；API 挂起可取消超时分类；history 尾行 JSON 完整。';
       Watch='SSH终端/状态徽标/自动重连、API发送取消重试、SQL连接。日志: %LOCALAPPDATA%\OpsTool\workbench\ssh_logs\*、history.jsonl -Tail 1 ConvertFrom-Json、Get-WinEvent Application。句柄: 各阶段 GDI/USER 回基线±2/±8。' },
    @{ Id='D2'; Budget=180; Title='强杀 → 重启 → 残留清理';
       Steps='开大文件 SFTP 下载进度>10%→Stop-Process -Name OpsTool-Demo-x64 -Force→确认无进程→不删 .opstool-instances 立即用同 -data-dir 重启→看是否成功/恢复提示→重启后 workspace-check。搜 .sftpdl-* .wspstage-* .wspjournal-* .opstool-export-*.tmp .api-resp-* 等；Get-Content history.jsonl -Tail 1 | ConvertFrom-Json。';
       Expect='强杀后立即重启成功，不能报 工作区正在使用；无 .sftpdl-* 临时残留；history 尾行合法；-workspace-check PASS；仅 1 个新进程。';
       Watch='.opstool-instances 单实例锁、workspace.RecoverPending/workspace-import.journal、SFTP temp、history.jsonl、ssh_logs、tracer。日志: Application Level2 无 Application Error；句柄: 强杀前后/重启后 GetGuiResources。' }
)

foreach ($m in $manual) {
    Write-Host ''
    Write-Host ("=" * 78)
    Write-Host ("[{0}] {1}  (预算 {2}s)" -f $m.Id, $m.Title, $m.Budget)
    Write-Host "操作步骤: $($m.Steps)"
    Write-Host "预期结果: $($m.Expect)"
    Write-Host "重点盯防 / 日志 / 句柄: $($m.Watch)"
    if (-not $GuideOnly) {
        $start = Get-Date
        $ans = Read-Host '完成后输入 p=PASS f=FAIL b=BLOCKED s=SKIP，直接回车=未执行(BLOCKED)'
        $elapsed = [math]::Round(((Get-Date) - $start).TotalSeconds, 1)
        $result = switch ($ans.ToLowerInvariant()) { 'p' {'PASS'} 'f' {'FAIL'} 's' {'SKIP'} default {'BLOCKED'} }
        $note = Read-Host '证据/备注(可空)'
        if ($result -eq 'FAIL') { Add-Failure "$($m.Id) FAIL: $note" }
        if ($result -eq 'BLOCKED' -or $result -eq 'SKIP') { Add-Failure "$($m.Id) ${result}: $note" }
        $script:Rows.Add([pscustomobject]@{Id=$m.Id; Scenario=$m.Title; Result=$result; Seconds=$elapsed; Evidence=''; Note=$note}) | Out-Null
    }
}

# ---------------------------------------------------------------------------
# Write record + result
# ---------------------------------------------------------------------------
$status = if ($script:Failures.Count -eq 0 -and -not $GuideOnly) { 'PASS' } elseif ($script:Failures.Count -gt 0) { 'FAIL' } else { 'GUIDE_ONLY' }
$record = [ordered]@{
    timestamp = (Get-Date).ToString('o'); stamp = $stamp; distDir = $DistDir; revision = $rev
    machine = $env:COMPUTERNAME; user = $env:USERNAME; os = [System.Environment]::OSVersion.VersionString
    preflightOk = $precheckOk; hashCheckSkipped = [bool]$SkipHashCheck; status = $status
    failures = $script:Failures.ToArray(); rows = $script:Rows.ToArray(); auto = $auto
}
$recordJson = Join-Path $outFull 'record.json'
$record | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath $recordJson -Encoding UTF8
$md = New-Object System.Collections.Generic.List[string]
$md.Add('# OpsTool 发布前实机巡检记录（自动生成）')
$md.Add('')
$md.Add("- 时间: $($record.timestamp)   机器: $($record.machine)   用户: $($record.user)   OS: $($record.os)")
$md.Add("- 包: $DistDir   REVISION: $rev   预检: $precheckOk   总判定: $status")
$md.Add('')
$md.Add('| ID | 场景 | 结果 | 用时(s) | 证据 | 备注 |')
$md.Add('|---|---|---|---:|---|---|')
foreach ($r in $script:Rows) { $md.Add("| $($r.Id) | $($r.Scenario) | $($r.Result) | $($r.Seconds) | $($r.Evidence) | $($r.Note) |") }
if ($script:Failures.Count -gt 0) {
    $md.Add('')
    $md.Add('## 失败/阻塞')
    foreach ($f in $script:Failures) { $md.Add("- $f") }
}
$recordMd = Join-Path $outFull 'record.md'
$md | Set-Content -LiteralPath $recordMd -Encoding UTF8
Write-Host ''
Write-Host "PREFLIGHT_OK=$precheckOk  STATUS=$status"
Write-Host "REPORT=$recordJson"
Write-Host "RECORD=$recordMd"
if ($script:Failures.Count -gt 0) { exit 1 }
exit 0
