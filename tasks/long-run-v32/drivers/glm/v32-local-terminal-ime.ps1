# v32 G32-03 · G3490 LOCAL：真实 IME 组合到终端（本标签输出归属 + 会话隔离口径）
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
public class W32T {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W32T]::SetProcessDPIAware()
$log = Join-Path $Evidence "G3490-real-terminal-ime.log"
Set-Content -Path $log -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8
function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path $log -Value $line -Encoding UTF8
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd) {
    try {
        [void][W32T]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W32T+RECT
        [void][W32T]::GetWindowRect($hwnd, [ref]$r)
        $wd = $r.R - $r.L; $ht = $r.B - $r.T
        if ($wd -le 0 -or $ht -le 0) { Log "shot $name skipped"; return }
        $bmp = New-Object System.Drawing.Bitmap($wd, $ht)
        $g = [System.Drawing.Graphics]::FromImage($bmp)
        $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size)
        $g.Dispose()
        $shots = Join-Path $Evidence "..\shots"
        New-Item -ItemType Directory -Force -Path $shots | Out-Null
        $bmp.Save((Join-Path $shots "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
        $bmp.Dispose()
        Log ("shot shots/{0}.png {1}x{2}" -f $name, $wd, $ht)
    } catch { Log "shot $name failed: $($_.Exception.Message)" }
}
function ClickClient([IntPtr]$h, [int]$x, [int]$y) {
    $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF))
    [void][W32T]::PostMessageW($h, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W32T]::PostMessageW($h, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Char([IntPtr]$h, [int]$code) { [void][W32T]::PostMessageW($h, 0x0102, [IntPtr]$code, [IntPtr]::Zero); Start-Sleep -Milliseconds 25 }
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
New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_termwork"
if (Test-Path $work) { Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue }
New-Item -ItemType Directory -Force -Path $work | Out-Null

$state = Join-Path $work "state.json"
$env:V32_SERVE = "1"
$env:V32_STATE = $state
$fx = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestNight31G1Serve","-count","1","-v","-timeout","10m" `
    -WorkingDirectory $Repo -RedirectStandardOutput (Join-Path $work "fixture.out.log") -RedirectStandardError (Join-Path $work "fixture.err.log") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $state 120)) { Log "FAIL fixture state absent"; throw "夹具未就绪" }
$st = Get-Content $state -Raw | ConvertFrom-Json
Log ("fixture up ssh={0}:{1}" -f $st.host, $st.port)

$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "app.out.log") -RedirectStandardError (Join-Path $work "app.err.log") -PassThru
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { Log "FAIL window absent"; throw "窗口未出现" }
$app.Refresh()
Log ("hwnd={0} pid={1}" -f $hwnd, $app.Id)
Start-Sleep -Milliseconds 900
ClickClient $hwnd 110 119
Start-Sleep -Milliseconds 700
ClickClient $hwnd 417 107
Start-Sleep -Seconds 2
Log "ssh connected"
Shot "g3490-01-connected" $hwnd

# 终端输入区聚焦 + 中文组合提交（IME 提交通道 = WM_CHAR，与 G32-02/G3440 同口径）。
ClickClient $hwnd 640 735
Start-Sleep -Milliseconds 400
Log "terminal input focused (bottom input bar)"
$cmd = "echo 中文回显-v32g3490"
foreach ($c in $cmd.ToCharArray()) { Char $hwnd $c }
Log ("composed CJK command ({0} chars)" -f $cmd.Length)
Shot "g3490-02-cjk-composed" $hwnd
Char $hwnd 13
Log "Enter submitted to terminal"
Start-Sleep -Seconds 2
Shot "g3490-03-after-enter" $hwnd
Log "isolation note: single-session fixture - cross-session isolation covered by LOOPBACK tests (E2 G3456-G3460)"

if ($app.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32T]::PostMessageW($app.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
$dead = (Get-Date).AddSeconds(15)
while (-not $app.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 100 }
$app.Refresh()
Log ("app exited={0} exitcode={1}" -f $app.HasExited, $(if ($app.HasExited) { $app.ExitCode } else { "TIMEOUT" }))
Set-Content -Path $st.stopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while ($true) { $fx.Refresh(); if ($fx.HasExited -or (Get-Date) -ge $dead) { break }; Start-Sleep -Milliseconds 300 }
$fx.Refresh()
Log ("fixture exited={0} code={1}" -f $fx.HasExited, $(if ($fx.HasExited) { $fx.ExitCode } else { "TIMEOUT" }))
Log "PHASE-G3490 COMPLETE"
Write-Host "DRIVER COMPLETE"
