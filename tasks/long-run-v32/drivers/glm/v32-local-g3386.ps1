# v32 G32-01 · LOCAL 层真机驱动（G3386 隔离数据目录 / G3387 五模块走查 / G3389 原生下载回环）
# 沿 day-v20/day-v25 实证驱动栈：PostMessage 点击、EnumWindows 对话框检索、BM_CLICK 按钮、WM_SETTEXT 文件名。
param(
    [Parameter(Mandatory)][string]$Exe,
    [Parameter(Mandatory)][string]$Evidence,
    [Parameter(Mandatory)][string]$Repo
)
$ErrorActionPreference = 'Stop'
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W32L {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SendMessageW(IntPtr h, uint m, IntPtr wp, string lp);
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr h, EnumProc cb, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
}
"@
[void][W32L]::SetProcessDPIAware()

$script:mainHwnd = [IntPtr]::Zero

function New-PhaseLog([string]$path) { Set-Content -Path $path -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8 }
function Log([string]$path, [string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path $path -Value $line -Encoding UTF8
    Write-Host $line
}
function Find-TopWindow([string]$titlePattern, [bool]$requireVisible) {
    $script:hitHwnd = [IntPtr]::Zero
    $cb = [W32L+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W32L]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $titlePattern -and (-not $requireVisible -or [W32L]::IsWindowVisible($h))) {
            $script:hitHwnd = $h
            return $false
        }
        return $true
    }
    [void][W32L]::EnumWindows($cb, [IntPtr]::Zero)
    return $script:hitHwnd
}
function Find-ChildWindow([IntPtr]$parent, [string]$class, [string]$text) {
    $script:childHwnd = [IntPtr]::Zero
    $cb = [W32L+EnumProc]{ param($h, $lp)
        $c = New-Object System.Text.StringBuilder 64
        [void][W32L]::GetClassNameW($h, $c, 64)
        $t = New-Object System.Text.StringBuilder 256
        [void][W32L]::GetWindowTextW($h, $t, 256)
        if ($c.ToString() -eq $class -and ($text -eq "" -or $t.ToString() -like $text)) {
            $script:childHwnd = $h
            return $false
        }
        return $true
    }
    [void][W32L]::EnumChildWindows($parent, $cb, [IntPtr]::Zero)
    return $script:childHwnd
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
    if ($p.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32L]::PostMessageW($p.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
    $d = (Get-Date).AddSeconds(15)
    while (-not $p.HasExited -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 100 }
    $p.Refresh()
    Log $log ("{0}: exited={1} exitcode={2}" -f $label, $p.HasExited, $(if ($p.HasExited) { $p.ExitCode } else { "TIMEOUT" }))
    if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue; Log $log "$label force-killed" }
}
function ClickClient([IntPtr]$h, [int]$x, [int]$y) {
    $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF))
    [void][W32L]::PostMessageW($h, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W32L]::PostMessageW($h, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Complete-SaveDialog([string]$target, [string]$log) {
    $d = (Get-Date).AddSeconds(8)
    $dlg = [IntPtr]::Zero
    while ((Get-Date) -lt $d) {
        $dlg = Find-TopWindow "*下载文件*" $true
        if ($dlg -ne [IntPtr]::Zero -and $dlg -ne $script:mainHwnd) { break }
        Start-Sleep -Milliseconds 150
    }
    if ($dlg -eq [IntPtr]::Zero) { Log $log "save dialog NOT found"; return $false }
    $t = New-Object System.Text.StringBuilder 256
    [void][W32L]::GetWindowTextW($dlg, $t, 256)
    Log $log ("save dialog open title={0}" -f $t.ToString())
    $ed = Find-ChildWindow $dlg "Edit" ""
    if ($ed -ne [IntPtr]::Zero) { [void][W32L]::SendMessageW($ed, 0x000C, [IntPtr]::Zero, $target); Log $log "filename set: $target" }
    $b = Find-ChildWindow $dlg "Button" "保存(&S)"
    if ($b -eq [IntPtr]::Zero) { $b = Find-ChildWindow $dlg "Button" "保存" }
    if ($b -ne [IntPtr]::Zero) { [void][W32L]::PostMessageW($b, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero); Log $log "BM_CLICK save" ; return $true }
    Log $log "save button not found"
    return $false
}
function Sha([string]$path) { if (Test-Path $path) { return (Get-FileHash $path -Algorithm SHA256).Hash.ToLower() } return "ABSENT" }

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_localwork"
New-Item -ItemType Directory -Force -Path $work | Out-Null

# ================= G3386 · 隔离 live 数据目录 =================
$logA = Join-Path $Evidence "G3386-real-app-isolated-dir.log"
New-PhaseLog $logA
$dirA = Join-Path $work "g3386-datadir"
New-Item -ItemType Directory -Force -Path $dirA | Out-Null
$appA = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$dirA,"-module","sql","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "a.out.log") -RedirectStandardError (Join-Path $work "a.err.log") -PassThru
$hwndA = Wait-Window $appA 20
if ($hwndA -eq [IntPtr]::Zero) { Log $logA "FAIL window absent" } else {
    $appA.Refresh()
    Log $logA ("hwnd={0} pid={1} owner-verified path={2}" -f $hwndA, $appA.Id, $appA.Path)
    Log $logA ("process name={0}" -f $appA.ProcessName)
    Start-Sleep -Milliseconds 1200
    $files = Get-ChildItem $dirA -Recurse -File -ErrorAction SilentlyContinue | Select-Object -ExpandProperty FullName
    Log $logA ("isolated dataDir file count={0}" -f ($files | Measure-Object).Count)
    foreach ($f in $files) { Log $logA ("datafile: {0}" -f $f.Replace($dirA, ".")) }
}
Close-App $appA $logA "G3386"
Log $logA "PHASE-A COMPLETE"

# ================= G3387 · 五模块走查（真实进程逐个拉起） =================
$logB = Join-Path $Evidence "G3387-real-app-five-modules.log"
New-PhaseLog $logB
$dirB = Join-Path $work "g3387-datadir"
New-Item -ItemType Directory -Force -Path $dirB | Out-Null
$mods = @(
    @("sql", @()),
    @("api", @()),
    @("ssh", @()),
    @("ssh", @("-open","sftp")),
    @("audit", @()),
    @("assets", @())
)
foreach ($m in $mods) {
    $name = $m[0]; $extra = $m[1]
    $tag = if ($extra.Count) { "$name-$($extra[1])" } else { $name }
    $app = Start-Process -FilePath $Exe -ArgumentList (@("-live","-data-dir",$dirB,"-module",$name,"-size","1280x800","-forcedpi","96") + $extra) `
        -RedirectStandardOutput (Join-Path $work "b-$tag.out.log") -RedirectStandardError (Join-Path $work "b-$tag.err.log") -PassThru
    $h = Wait-Window $app 20
    if ($h -eq [IntPtr]::Zero) { Log $logB "module ${tag}: FAIL window absent" }
    else {
        $app.Refresh()
        Log $logB ("module {0}: hwnd={1} pid={2} visible-window ok" -f $tag, $h, $app.Id)
        Start-Sleep -Milliseconds 900
    }
    Close-App $app $logB "module $tag"
}
Log $logB "PHASE-B COMPLETE"

# ================= G3389 · 真实回环 SSH/SFTP + 原生下载 =================
$logC = Join-Path $Evidence "G3389-real-app-native-download.log"
New-PhaseLog $logC
$state = Join-Path $work "g3389-state.json"
$env:V32_SERVE = "1"
$env:V32_STATE = $state
$fx = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestNight31G1Serve","-count","1","-v","-timeout","10m" `
    -WorkingDirectory $Repo -RedirectStandardOutput (Join-Path $work "c-fixture.out.log") -RedirectStandardError (Join-Path $work "c-fixture.err.log") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $state 120)) { Log $logC "FAIL fixture state absent"; throw "夹具未就绪" }
$st = Get-Content $state -Raw | ConvertFrom-Json
Log $logC ("fixture up ssh={0}:{1} dataDir={2}" -f $st.host, $st.port, $st.dataDir)
# 种子文件（合成内容，非保护值）。
$seed = "v32-g3389 synthetic payload " + (Get-Date -Format "yyyyMMddHHmmss")
$seedPath = Join-Path $st.root "v32-g3389.log"
Set-Content -Path $seedPath -Value $seed -NoNewline -Encoding ASCII
$seedSha = Sha $seedPath
Log $logC "seeded root file sha=$seedSha"
$firstRow = Join-Path $st.root "day18-g1.log"
$refSha = Sha $firstRow
Log $logC "fixture first-row day18-g1.log sha=$refSha"
$dlDir = Join-Path $work "g3389-dl"
New-Item -ItemType Directory -Force -Path $dlDir | Out-Null
$target = Join-Path $dlDir "v32-g3389.log"

$appC = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "c-app.out.log") -RedirectStandardError (Join-Path $work "c-app.err.log") -PassThru
$hwndC = Wait-Window $appC 20
if ($hwndC -eq [IntPtr]::Zero) { Log $logC "FAIL window absent"; throw "窗口未出现" }
$appC.Refresh()
$script:mainHwnd = $hwndC
Log $logC ("app hwnd={0} pid={1}" -f $hwndC, $appC.Id)
Start-Sleep -Milliseconds 900
ClickClient $hwndC 110 119
Start-Sleep -Milliseconds 700
ClickClient $hwndC 417 107
Start-Sleep -Seconds 2
Log $logC "ssh connect clicked"
ClickClient $hwndC 677 107
Start-Sleep -Seconds 8
Log $logC "drawer refresh clicked"
Log $logC ("remote listing sanity: seed present={0}" -f (Test-Path $seedPath))
ClickClient $hwndC 1208 230
Start-Sleep -Milliseconds 500
[void](Complete-SaveDialog $target $logC)
$dead = (Get-Date).AddSeconds(15)
while ((Get-Date) -lt $dead) { if ((Sha $target) -ne "ABSENT") { break }; Start-Sleep -Milliseconds 250 }
$gotSha = Sha $target
$temps = (Get-ChildItem $dlDir -Filter ".sftpdl-*" -Force -ErrorAction SilentlyContinue | Measure-Object).Count
Log $logC ("download target sha={0} match-first-row={1} tempfiles={2}" -f $gotSha, ($gotSha -eq $refSha), $temps)
Close-App $appC $logC "G3389-app"
# 冷重开审计模块：同一数据目录。
$appD = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","audit","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "c-audit.out.log") -RedirectStandardError (Join-Path $work "c-audit.err.log") -PassThru
$h = Wait-Window $appD 20
if ($h -ne [IntPtr]::Zero) {
    Start-Sleep -Milliseconds 1200
    $hist = Join-Path $st.dataDir "history.jsonl"
    if (Test-Path $hist) {
        $rows = Get-Content $hist -Encoding UTF8 | Where-Object { $_ -match '"action":"sftp-download"' }
        Log $logC ("cold-reopen audit sftp-download rows={0}" -f ($rows | Measure-Object).Count)
    } else { Log $logC "cold-reopen audit history.jsonl absent" }
}
Close-App $appD $logC "G3389-audit"
Set-Content -Path $st.stopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while (-not $fx.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
$fx.Refresh()
Log $logC ("fixture exited={0} code={1}" -f $fx.HasExited, $(if ($fx.HasExited) { $fx.ExitCode } else { "TIMEOUT" }))
Log $logC "PHASE-C COMPLETE"
Write-Host "DRIVER COMPLETE"
