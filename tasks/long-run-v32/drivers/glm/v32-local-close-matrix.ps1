# v32 G32-05 · LOCAL 关停路径矩阵（G3561 Alt+F4 等效 / G3562 在飞关窗 / G3563 Esc vs 关窗 / G3564 双实例）
param(
    [Parameter(Mandatory)][string]$Exe,
    [Parameter(Mandatory)][string]$Evidence,
    [Parameter(Mandatory)][string]$Repo
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W32X {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr h, EnumProc cb, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SendMessageW(IntPtr h, uint m, IntPtr wp, string lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h, StringBuilder sb, int max);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W32X]::SetProcessDPIAware()
function New-PhaseLog([string]$path) { Set-Content -Path $path -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8 }
function Log([string]$path, [string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path $path -Value $line -Encoding UTF8
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd, [string]$log) {
    try {
        [void][W32X]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W32X+RECT
        [void][W32X]::GetWindowRect($hwnd, [ref]$r)
        $wd = $r.R - $r.L; $ht = $r.B - $r.T
        if ($wd -le 0 -or $ht -le 0) { Log $log "shot $name skipped"; return }
        $bmp = New-Object System.Drawing.Bitmap($wd, $ht)
        $g = [System.Drawing.Graphics]::FromImage($bmp)
        $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size)
        $g.Dispose()
        $shots = Join-Path $Evidence "..\shots"
        New-Item -ItemType Directory -Force -Path $shots | Out-Null
        $bmp.Save((Join-Path $shots "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
        $bmp.Dispose()
        Log $log ("shot shots/{0}.png {1}x{2}" -f $name, $wd, $ht)
    } catch { Log $log "shot $name failed: $($_.Exception.Message)" }
}
function ClickClient([IntPtr]$h, [int]$x, [int]$y) {
    $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF))
    [void][W32X]::PostMessageW($h, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W32X]::PostMessageW($h, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Wait-Window([System.Diagnostics.Process]$p, [int]$s) {
    $d = (Get-Date).AddSeconds($s)
    while ((Get-Date) -lt $d) { $p.Refresh(); if ($p.MainWindowHandle -ne [IntPtr]::Zero) { return $p.MainWindowHandle }; Start-Sleep -Milliseconds 200 }
    return [IntPtr]::Zero
}
function Wait-File([string]$path, [int]$sec) {
    $d = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $d) { if (Test-Path $path) { return $true }; Start-Sleep -Milliseconds 200 }
    return $false
}
function Close-App([System.Diagnostics.Process]$p, [string]$log, [string]$label) {
    if ($p.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32X]::PostMessageW($p.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
    $d = (Get-Date).AddSeconds(15)
    while (-not $p.HasExited -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 100 }
    $p.Refresh()
    Log $log ("{0}: exited={1} exitcode={2}" -f $label, $p.HasExited, $(if ($p.HasExited) { $p.ExitCode } else { "TIMEOUT" }))
    if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
}
function AltF4Close([System.Diagnostics.Process]$p, [string]$log, [string]$label) {
    # Alt+F4 等效路径：WM_SYSCOMMAND + SC_CLOSE（系统对 Alt+F4 的派发结果）。
    if ($p.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32X]::PostMessageW($p.MainWindowHandle, 0x0112, [IntPtr]0xF060, [IntPtr]::Zero) }
    $d = (Get-Date).AddSeconds(15)
    while (-not $p.HasExited -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 100 }
    $p.Refresh()
    Log $log ("{0}: SC_CLOSE exited={1} exitcode={2}" -f $label, $p.HasExited, $(if ($p.HasExited) { $p.ExitCode } else { "TIMEOUT" }))
    if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue; Log $log "$label force-killed" }
}
function Find-TopWindowLike([string]$titlePattern) {
    $script:hitHwnd = [IntPtr]::Zero
    $cb = [W32X+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W32X]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $titlePattern) { $script:hitHwnd = $h; return $false }
        return $true
    }
    [void][W32X]::EnumWindows($cb, [IntPtr]::Zero)
    return $script:hitHwnd
}
function Find-ChildByClass([IntPtr]$parent, [string]$class) {
    $script:childHit = [IntPtr]::Zero
    $cb = [W32X+EnumProc]{ param($h, $lp)
        $c = New-Object System.Text.StringBuilder 64
        [void][W32X]::GetClassNameW($h, $c, 64)
        if ($c.ToString() -eq $class) { $script:childHit = $h; return $false }
        return $true
    }
    [void][W32X]::EnumChildWindows($parent, $cb, [IntPtr]::Zero)
    return $script:childHit
}
function Find-ChildByText([IntPtr]$parent, [string]$text) {
    $script:childHit2 = [IntPtr]::Zero
    $cb = [W32X+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W32X]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $text) { $script:childHit2 = $h; return $false }
        return $true
    }
    [void][W32X]::EnumChildWindows($parent, $cb, [IntPtr]::Zero)
    return $script:childHit2
}

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_closework"
if (Test-Path $work) { Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue }
New-Item -ItemType Directory -Force -Path $work | Out-Null

# 夹具（供 G3562 在飞传输）
$state = Join-Path $work "state.json"
$env:V32_SERVE = "1"
$env:V32_STATE = $state
$fx = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestNight31G1Serve","-count","1","-v","-timeout","12m" `
    -WorkingDirectory $Repo -RedirectStandardOutput (Join-Path $work "fixture.out.log") -RedirectStandardError (Join-Path $work "fixture.err.log") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $state 120)) { throw "夹具未就绪" }
$st = Get-Content $state -Raw | ConvertFrom-Json

# ============ G3561 · 空闲窗口 Alt+F4 等效关闭 ============
$logA = Join-Path $Evidence "G3561-real-altf4-idle.log"
New-PhaseLog $logA
$dirA = Join-Path $work "g3561-data"
New-Item -ItemType Directory -Force -Path $dirA | Out-Null
$appA = Start-Process -FilePath $Exe -ArgumentList "-module","sql","-size","1280x800","-forcedpi","96","-data-dir",$dirA `
    -RedirectStandardOutput (Join-Path $work "a.out.log") -RedirectStandardError (Join-Path $work "a.err.log") -PassThru
$hA = Wait-Window $appA 20
if ($hA -eq [IntPtr]::Zero) { Log $logA "FAIL window absent" } else {
    $appA.Refresh()
    Log $logA ("hwnd={0} pid={1} owner={2}" -f $hA, $appA.Id, $appA.Path)
    Start-Sleep -Milliseconds 800
    AltF4Close $appA $logA "G3561"
}
Log $logA "PHASE-G3561 COMPLETE"

# ============ G3562 · 下载在飞关窗 ============
$logB = Join-Path $Evidence "G3562-real-inflight-close.log"
New-PhaseLog $logB
$dlDir = Join-Path $work "downloads"
New-Item -ItemType Directory -Force -Path $dlDir | Out-Null
$appB = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "b.out.log") -RedirectStandardError (Join-Path $work "b.err.log") -PassThru
$hB = Wait-Window $appB 20
if ($hB -eq [IntPtr]::Zero) { Log $logB "FAIL window absent" } else {
    Start-Sleep -Milliseconds 900
    ClickClient $hB 110 119
    Start-Sleep -Milliseconds 700
    ClickClient $hB 417 107
    Start-Sleep -Seconds 2
    ClickClient $hB 677 107
    Start-Sleep -Seconds 8
    ClickClient $hB 1208 230
    Start-Sleep -Milliseconds 500
    $dlg = Find-TopWindowLike "*下载文件*"
    if ($dlg -ne [IntPtr]::Zero) {
        $ed = Find-ChildByClass $dlg "Edit"
        if ($ed -ne [IntPtr]::Zero) { [void][W32X]::SendMessageW($ed, 0x000C, [IntPtr]::Zero, (Join-Path $dlDir "g3562-target.log")) }
        $b = Find-ChildByText $dlg "保存*"
        if ($b -ne [IntPtr]::Zero) { [void][W32X]::PostMessageW($b, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) }
        Start-Sleep -Seconds 2
        Log $logB "download started (in-flight)"
    } else { Log $logB "dialog absent - transfer not started" }
    AltF4Close $appB $logB "G3562"
    Start-Sleep -Milliseconds 800
    $hist = Join-Path $st.dataDir "history.jsonl"
    if (Test-Path $hist) {
        $c = (Get-Content $hist -Encoding UTF8 | Where-Object { $_ -match '"state":"canceled"' } | Measure-Object).Count
        $s = (Get-Content $hist -Encoding UTF8 | Where-Object { $_ -match '"state":"succeeded"' } | Measure-Object).Count
        Log $logB ("audit canceled={0} succeeded={1}" -f $c, $s)
    }
}
Log $logB "PHASE-G3562 COMPLETE"

# ============ G3563 · 对话框打开时 Esc vs Alt+F4 ============
$logC = Join-Path $Evidence "G3563-real-esc-vs-close.log"
New-PhaseLog $logC
$appC = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "c.out.log") -RedirectStandardError (Join-Path $work "c.err.log") -PassThru
$hC = Wait-Window $appC 20
if ($hC -eq [IntPtr]::Zero) { Log $logC "FAIL window absent" } else {
    Start-Sleep -Milliseconds 900
    ClickClient $hC 110 119
    Start-Sleep -Milliseconds 700
    ClickClient $hC 417 107
    Start-Sleep -Seconds 2
    ClickClient $hC 677 107
    Start-Sleep -Seconds 8
    ClickClient $hC 1208 230
    Start-Sleep -Milliseconds 800
    $dlgC = Find-TopWindowLike "*下载文件*"
    if ($dlgC -ne [IntPtr]::Zero) {
        Log $logC "dialog open"
        [void][W32X]::PostMessageW($dlgC, 0x0100, [IntPtr]0x1B, [IntPtr]::Zero)
        Start-Sleep -Milliseconds 60
        [void][W32X]::PostMessageW($dlgC, 0x0101, [IntPtr]0x1B, [IntPtr]::Zero)
        Start-Sleep -Milliseconds 800
        $still = Find-TopWindowLike "*下载文件*"
        $appC.Refresh()
        Log $logC ("after Esc: dialog-open={0} app-alive={1}" -f ($still -ne [IntPtr]::Zero), (-not $appC.HasExited))
        Shot "g3563-01-after-esc" $hC $logC
        AltF4Close $appC $logC "G3563"
    } else { Log $logC "FAIL dialog absent"; Close-App $appC $logC "G3563" }
}
Log $logC "PHASE-G3563 COMPLETE"

# ============ G3564 · 双实例只关一方 ============
$logD = Join-Path $Evidence "G3564-real-dual-instance.log"
New-PhaseLog $logD
$dirD1 = Join-Path $work "g3564-data1"
$dirD2 = Join-Path $work "g3564-data2"
New-Item -ItemType Directory -Force -Path $dirD1 | Out-Null
New-Item -ItemType Directory -Force -Path $dirD2 | Out-Null
$app1 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$dirD1,"-module","sql","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "d1.out.log") -RedirectStandardError (Join-Path $work "d1.err.log") -PassThru
$app2 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$dirD2,"-module","api","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "d2.out.log") -RedirectStandardError (Join-Path $work "d2.err.log") -PassThru
$h1 = Wait-Window $app1 20
$h2 = Wait-Window $app2 20
if ($h1 -ne [IntPtr]::Zero -and $h2 -ne [IntPtr]::Zero) {
    Log $logD ("two instances pid1={0} pid2={1}" -f $app1.Id, $app2.Id)
    AltF4Close $app1 $logD "instance1"
    Start-Sleep -Milliseconds 800
    $app2.Refresh()
    Log $logD ("instance2 alive after closing 1: {0}" -f (-not $app2.HasExited))
    ClickClient $h2 268 23   # 实例2切 API 导航仍响应
    Start-Sleep -Milliseconds 600
    Shot "g3564-01-instance2-alive" $h2 $logD
    Close-App $app2 $logD "instance2"
} else { Log $logD "FAIL instance window absent" }
Log $logD "PHASE-G3564 COMPLETE"

Set-Content -Path $st.stopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while ($true) { $fx.Refresh(); if ($fx.HasExited -or (Get-Date) -ge $dead) { break }; Start-Sleep -Milliseconds 300 }
$fx.Refresh()
Log $logA ("fixture exited={0} code={1}" -f $fx.HasExited, $(if ($fx.HasExited) { $fx.ExitCode } else { "TIMEOUT" }))
Write-Host "DRIVER COMPLETE"
