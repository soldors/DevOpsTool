# v32 G32-04 · LOCAL 三相驱动（G3515 剪贴板独立读回 / G3537 资产表单中文 / G3539 深浅截图）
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
public class W32C {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr h, EnumProc cb, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SendMessageW(IntPtr h, uint m, IntPtr wp, string lp);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W32C]::SetProcessDPIAware()
function New-PhaseLog([string]$path) { Set-Content -Path $path -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8 }
function Log([string]$path, [string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path $path -Value $line -Encoding UTF8
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd, [string]$log) {
    try {
        [void][W32C]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W32C+RECT
        [void][W32C]::GetWindowRect($hwnd, [ref]$r)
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
    [void][W32C]::PostMessageW($h, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W32C]::PostMessageW($h, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Char([IntPtr]$h, [int]$code) { [void][W32C]::PostMessageW($h, 0x0102, [IntPtr]$code, [IntPtr]::Zero); Start-Sleep -Milliseconds 25 }
function VKey([IntPtr]$h, [int]$vk) {
    [void][W32C]::PostMessageW($h, 0x0100, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 40
    [void][W32C]::PostMessageW($h, 0x0101, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 60
}
function CtrlKey([IntPtr]$h, [int]$vk) {
    [void][W32C]::PostMessageW($h, 0x0100, [IntPtr]0x11, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 60
    [void][W32C]::PostMessageW($h, 0x0100, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 60
    [void][W32C]::PostMessageW($h, 0x0101, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 40
    [void][W32C]::PostMessageW($h, 0x0101, [IntPtr]0x11, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 60
}

function Find-TopWindowLike([string]$titlePattern) {
    $script:hitHwnd = [IntPtr]::Zero
    $cb = [W32C+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W32C]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $titlePattern) { $script:hitHwnd = $h; return $false }
        return $true
    }
    [void][W32C]::EnumWindows($cb, [IntPtr]::Zero)
    return $script:hitHwnd
}
function Find-ChildByClass([IntPtr]$parent, [string]$class) {
    $script:childHit = [IntPtr]::Zero
    $cb = [W32C+EnumProc]{ param($h, $lp)
        $c = New-Object System.Text.StringBuilder 64
        [void][W32C]::GetClassNameW($h, $c, 64)
        if ($c.ToString() -eq $class) { $script:childHit = $h; return $false }
        return $true
    }
    [void][W32C]::EnumChildWindows($parent, $cb, [IntPtr]::Zero)
    return $script:childHit
}
function Find-ChildByText([IntPtr]$parent, [string]$text) {
    $script:childHit2 = [IntPtr]::Zero
    $cb = [W32C+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W32C]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $text) { $script:childHit2 = $h; return $false }
        return $true
    }
    [void][W32C]::EnumChildWindows($parent, $cb, [IntPtr]::Zero)
    return $script:childHit2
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
    if ($p.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32C]::PostMessageW($p.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
    $d = (Get-Date).AddSeconds(15)
    while (-not $p.HasExited -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 100 }
    $p.Refresh()
    Log $log ("{0}: exited={1} exitcode={2}" -f $label, $p.HasExited, $(if ($p.HasExited) { $p.ExitCode } else { "TIMEOUT" }))
    if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
}

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_clipwork"
if (Test-Path $work) { Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue }
New-Item -ItemType Directory -Force -Path $work | Out-Null
$dlDir = Join-Path $work "downloads"
New-Item -ItemType Directory -Force -Path $dlDir | Out-Null

# ============ 预置：真实传输产生审计行 ============
$state = Join-Path $work "state.json"
$env:V32_SERVE = "1"
$env:V32_STATE = $state
$fx = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestNight31G1Serve","-count","1","-v","-timeout","10m" `
    -WorkingDirectory $Repo -RedirectStandardOutput (Join-Path $work "fixture.out.log") -RedirectStandardError (Join-Path $work "fixture.err.log") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $state 120)) { throw "夹具未就绪" }
$st = Get-Content $state -Raw | ConvertFrom-Json
$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "app.out.log") -RedirectStandardError (Join-Path $work "app.err.log") -PassThru
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }
$app.Refresh()
Start-Sleep -Milliseconds 900
ClickClient $hwnd 110 119
Start-Sleep -Milliseconds 700
ClickClient $hwnd 417 107
Start-Sleep -Seconds 2
ClickClient $hwnd 677 107
Start-Sleep -Seconds 8
ClickClient $hwnd 1208 230
Start-Sleep -Milliseconds 500
# 对话框：直接保存到 downloads（BM_CLICK 保存）
$dlg = Find-TopWindowLike "*下载文件*"
if ($dlg -ne [IntPtr]::Zero) {
    $ed = Find-ChildByClass $dlg "Edit"
    if ($ed -ne [IntPtr]::Zero) { [void][W32C]::SendMessageW($ed, 0x000C, [IntPtr]::Zero, (Join-Path $dlDir "g3515-src.log")) }
    $b = Find-ChildByText $dlg "保存*"
    if ($b -ne [IntPtr]::Zero) { [void][W32C]::PostMessageW($b, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) }
    Start-Sleep -Seconds 3
}
$hist = Join-Path $st.dataDir "history.jsonl"
$rows = 0
if (Test-Path $hist) { $rows = (Get-Content $hist -Encoding UTF8 | Where-Object { $_ -match '"action":"sftp-download"' } | Measure-Object).Count }
Write-Host "audit rows after real download: $rows"

# ============ G3515 · 剪贴板独立进程读回安全摘要 ============
$logA = Join-Path $Evidence "G3515-real-clipboard-readback.log"
New-PhaseLog $logA
Log $logA ("real download audit rows={0} (prerequisite)" -f $rows)
ClickClient $hwnd 519 23   # 审计模块
Start-Sleep -Milliseconds 1200
Shot "g3515-01-audit-rows" $hwnd $logA
ClickClient $hwnd 400 160  # 第一行 → 详情
Start-Sleep -Milliseconds 900
Shot "g3515-02-detail" $hwnd $logA
Set-Clipboard -Value "" -ErrorAction SilentlyContinue
$found = $false
for ($i = 0; $i -lt 6; $i++) {
    VKey $hwnd 0x09   # Tab 步进焦点
    Start-Sleep -Milliseconds 200
    VKey $hwnd 0x0D   # Enter 触发当前焦点动作
    Start-Sleep -Milliseconds 600
    $clip = Get-Clipboard -Raw -ErrorAction SilentlyContinue
    if ($clip) {
        $len = $clip.Length
        $leak = ($clip -match "secret|password|day18-secret")
        Log $logA ("clipboard hit on try {0}: len={1} leak={2}" -f ($i + 1), $len, $leak)
        Log $logA ("clipboard head: " + $clip.Substring(0, [Math]::Min(160, $len)).Replace("`r", " ").Replace("`n", " "))
        $found = -not $leak
        break
    }
}
if ($found) { Log $logA "clipboard readback OK (independent process), masked" }
else { Log $logA "clipboard never populated - Tab/Enter walk did not reach copy action (recorded)" }
Close-App $app $logA "G3515-app"

# ============ G3537 · 资产连接表单中文输入 ============
$logB = Join-Path $Evidence "G3537-real-asset-form-cjk.log"
New-PhaseLog $logB
$app2 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","assets","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "app2.out.log") -RedirectStandardError (Join-Path $work "app2.err.log") -PassThru
$hwnd2 = Wait-Window $app2 20
if ($hwnd2 -eq [IntPtr]::Zero) { Log $logB "FAIL window absent" } else {
    Start-Sleep -Milliseconds 900
    Shot "g3537-01-assets" $hwnd2 $logB
    ClickClient $hwnd2 150 110   # 新建连接（盲坐标尝试）
    Start-Sleep -Milliseconds 700
    Shot "g3537-02-after-new" $hwnd2 $logB
    foreach ($c in "中文连接-测试".ToCharArray()) { Char $hwnd2 $c }
    Log $logB "typed CJK name (attempts at focused field)"
    Shot "g3537-03-cjk-typed" $hwnd2 $logB
    VKey $hwnd2 0x09
    Log $logB "Tab focus walk recorded"
    Shot "g3537-04-focus" $hwnd2 $logB
}
Close-App $app2 $logB "G3537-app"

# ============ G3539 · 同 DPI 深浅审计与追踪截图（仅自有窗口） ============
$logC = Join-Path $Evidence "G3539-real-theme-shots.log"
New-PhaseLog $logC
$app3 = Start-Process -FilePath $Exe -ArgumentList "-live","-theme","dark","-data-dir",$st.dataDir,"-module","audit","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "app3.out.log") -RedirectStandardError (Join-Path $work "app3.err.log") -PassThru
$h3 = Wait-Window $app3 20
if ($h3 -ne [IntPtr]::Zero) { Start-Sleep -Milliseconds 900; Shot "g3539-01-dark-audit" $h3 $logC }
Close-App $app3 $logC "dark-audit"
$app4 = Start-Process -FilePath $Exe -ArgumentList "-live","-theme","light","-data-dir",$st.dataDir,"-module","trace","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "app4.out.log") -RedirectStandardError (Join-Path $work "app4.err.log") -PassThru
$h4 = Wait-Window $app4 20
if ($h4 -ne [IntPtr]::Zero) { Start-Sleep -Milliseconds 900; Shot "g3539-02-light-trace" $h4 $logC }
Close-App $app4 $logC "light-trace"
Log $logC "own-window CopyFromScreen only (GetWindowRect bounds of own hwnd)"

Set-Content -Path $st.stopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while ($true) { $fx.Refresh(); if ($fx.HasExited -or (Get-Date) -ge $dead) { break }; Start-Sleep -Milliseconds 300 }
$fx.Refresh()
Log $logC ("fixture exited={0} code={1}" -f $fx.HasExited, $(if ($fx.HasExited) { $fx.ExitCode } else { "TIMEOUT" }))
Log $logC "ALL PHASES COMPLETE"
Write-Host "DRIVER COMPLETE"
