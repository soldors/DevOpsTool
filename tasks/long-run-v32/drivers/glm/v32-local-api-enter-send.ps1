# v32 G32-02 · G3435 LOCAL：API 页 Enter 发送 + 回焦 + 键盘探针对应
# 夹具 TestNight31G2Serve（V32_SERVE）回环 echo 记录实收；app -keyboardprobe 导出焦点链。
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
public class W32E {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W32E]::SetProcessDPIAware()
$script:mainHwnd = [IntPtr]::Zero

$log = Join-Path $Evidence "G3435-real-api-enter-send.log"
Set-Content -Path $log -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8
function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path $log -Value $line -Encoding UTF8
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd) {
    try {
        [void][W32E]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W32E+RECT
        [void][W32E]::GetWindowRect($hwnd, [ref]$r)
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
    [void][W32E]::PostMessageW($h, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W32E]::PostMessageW($h, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Char([IntPtr]$h, [int]$code) { [void][W32E]::PostMessageW($h, 0x0102, [IntPtr]$code, [IntPtr]::Zero); Start-Sleep -Milliseconds 25 }
function VKey([IntPtr]$h, [int]$vk) {
    [void][W32E]::PostMessageW($h, 0x0100, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 40
    [void][W32E]::PostMessageW($h, 0x0101, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 60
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

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_enterwork"
New-Item -ItemType Directory -Force -Path $work | Out-Null

# ---- 夹具：回环 echo（记录实收） ----
$state = Join-Path $work "g3435-state.json"
$env:V32_SERVE = "1"
$env:V32_STATE = $state
$fx = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestNight31G2Serve","-count","1","-v","-timeout","10m" `
    -WorkingDirectory $Repo -RedirectStandardOutput (Join-Path $work "fixture.out.log") -RedirectStandardError (Join-Path $work "fixture.err.log") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $state 120)) { Log "FAIL fixture state absent"; throw "夹具未就绪" }
$st = Get-Content $state -Raw | ConvertFrom-Json
Log ("fixture echo={0} dataDir={1}" -f $st.echoURL, $st.dataDir)

# ---- 应用：API 页（预置集合已含种子请求） ----
$appData = Join-Path $work "g3435-appdata"
New-Item -ItemType Directory -Force -Path $appData | Out-Null
$app = Start-Process -FilePath $Exe -ArgumentList "-live","-module","api","-size","1280x800","-forcedpi","96","-data-dir",$appData `
    -RedirectStandardOutput (Join-Path $work "app.out.log") -RedirectStandardError (Join-Path $work "app.err.log") -PassThru
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { Log "FAIL window absent"; throw "窗口未出现" }
$app.Refresh()
$script:mainHwnd = $hwnd
Log ("hwnd={0} pid={1}" -f $hwnd, $app.Id)
Start-Sleep -Milliseconds 1000
Shot "g3435-01-startup" $hwnd

# ---- URL 条键入回环地址 → Enter 发送 ----
ClickClient $hwnd 455 72
Start-Sleep -Milliseconds 300
VKey $hwnd 0x23   # END → 光标到末尾
for ($i = 0; $i -lt 60; $i++) { Char $hwnd 0x08 }   # 退格清空预置模板（day-v25 口径）
Log "cleared URL field (END + 60 backspaces)"
$url = $st.echoURL + "/g3435-enter-send"
foreach ($c in $url.ToCharArray()) { Char $hwnd $c }
Log ("typed clean loopback URL ({0} chars)" -f $url.Length)
Shot "g3435-02-url-typed" $hwnd
VKey $hwnd 0x0D   # WM_KEYDOWN 单通道发送（WM_CHAR 通道已用负例证伪防一次按键双发）
Log "Enter sent via WM_KEYDOWN 0x0D"
Start-Sleep -Seconds 2
Shot "g3435-03-after-enter" $hwnd

# ---- 回焦：再次点击 URL 条并输入回显字符 ----
ClickClient $hwnd 455 72
Start-Sleep -Milliseconds 300
foreach ($c in "-focus".ToCharArray()) { Char $hwnd $c }
Log "refocused URL bar and typed '-focus'"
Shot "g3435-04-refocused" $hwnd

# ---- 键盘探针：焦点链导出（独立实例，启动即导出后退出） ----
$probeOut = Join-Path $work "probe.out.log"
$probe = Start-Process -FilePath $Exe -ArgumentList "-keyboardprobe","-module","api","-size","1280x800","-forcedpi","96","-data-dir",$st.dataDir `
    -RedirectStandardOutput $probeOut -RedirectStandardError (Join-Path $work "probe.err.log") -PassThru -WindowStyle Hidden
$dead = (Get-Date).AddSeconds(30)
while (-not $probe.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
$probe.Refresh()
Log ("keyboardprobe exited={0} code={1}" -f $probe.HasExited, $(if ($probe.HasExited) { $probe.ExitCode } else { "TIMEOUT" }))
$probeLines = Get-Content $probeOut -Encoding UTF8 -ErrorAction SilentlyContinue | Select-Object -First 12
foreach ($l in $probeLines) { Log ("probe: {0}" -f $l) }

# ---- 关停并取回环实收 ----
if ($app.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32E]::PostMessageW($app.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
$dead = (Get-Date).AddSeconds(15)
while (-not $app.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 100 }
$app.Refresh()
Log ("app exited={0} exitcode={1}" -f $app.HasExited, $(if ($app.HasExited) { $app.ExitCode } else { "TIMEOUT" }))
try { Set-Content -Path $st.stopFile -Value "done" -Encoding ASCII -ErrorAction Stop; Log "stop file written" } catch { Log ("stop file write failed: " + $_.Exception.Message) }
$dead = (Get-Date).AddSeconds(20)
while ($true) { $fx.Refresh(); if ($fx.HasExited -or (Get-Date) -ge $dead) { break }; Start-Sleep -Milliseconds 300 }
Log ("fixture exited={0} code={1}" -f $fx.HasExited, $(if ($fx.HasExited) { $fx.ExitCode } else { "TIMEOUT" }))
Get-Content (Join-Path $work "fixture.out.log") -Encoding UTF8 | Where-Object { $_ -match "G2 回环实收" } | ForEach-Object { Log $_ }
$hist = Join-Path $appData "history.jsonl"
if (Test-Path $hist) {
    Get-Content $hist -Encoding UTF8 | ForEach-Object { Log ("audit-row: " + $_.Substring(0, [Math]::Min(220, $_.Length))) }
} else { Log "audit history.jsonl absent (no live send recorded)" }
Get-Content (Join-Path $work "app.err.log") -Encoding UTF8 -ErrorAction SilentlyContinue | Select-Object -First 4 | ForEach-Object { Log ("app.err: " + $_) }
Log "PHASE-G3435 COMPLETE"
Write-Host "DRIVER COMPLETE"
