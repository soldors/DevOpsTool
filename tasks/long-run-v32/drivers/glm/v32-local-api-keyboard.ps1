# v32 G32-02 · LOCAL 键盘/光标驱动（G3403 光标落点 / G3404 Home/End/方向/Delete 编辑）
# 沿 day-v20/day-v25 驱动栈：PostMessage 输入、SetForegroundWindow 截图、独占前台本次测试窗口。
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
public class W32K {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W32K]::SetProcessDPIAware()

$script:mainHwnd = [IntPtr]::Zero

function New-PhaseLog([string]$path) { Set-Content -Path $path -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8 }
function Log([string]$path, [string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path $path -Value $line -Encoding UTF8
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd, [string]$log) {
    try {
        [void][W32K]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W32K+RECT
        [void][W32K]::GetWindowRect($hwnd, [ref]$r)
        $wd = $r.R - $r.L; $ht = $r.B - $r.T
        if ($wd -le 0 -or $ht -le 0) { Log $log "shot $name skipped (${wd}x${ht})"; return }
        $bmp = New-Object System.Drawing.Bitmap($wd, $ht)
        $g = [System.Drawing.Graphics]::FromImage($bmp)
        $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size)
        $g.Dispose()
        $shots = Join-Path $Evidence "..\shots"
        New-Item -ItemType Directory -Force -Path $shots | Out-Null
        $bmp.Save((Join-Path $shots "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
        $bmp.Dispose()
        Log $log ("shot shots/{0}.png {1}x{2}" -f $name, $wd, $ht)
    } catch {
        Log $log "shot $name failed: $($_.Exception.Message)"
    }
}
function ClickClient([IntPtr]$h, [int]$x, [int]$y) {
    $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF))
    [void][W32K]::PostMessageW($h, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W32K]::PostMessageW($h, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Char([IntPtr]$h, [int]$code) { [void][W32K]::PostMessageW($h, 0x0102, [IntPtr]$code, [IntPtr]::Zero); Start-Sleep -Milliseconds 25 }
function VKey([IntPtr]$h, [int]$vk) {
    [void][W32K]::PostMessageW($h, 0x0100, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 40
    [void][W32K]::PostMessageW($h, 0x0101, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 60
}
function Wait-Window([System.Diagnostics.Process]$p, [int]$s) {
    $d = (Get-Date).AddSeconds($s)
    while ((Get-Date) -lt $d) { $p.Refresh(); if ($p.MainWindowHandle -ne [IntPtr]::Zero) { return $p.MainWindowHandle }; Start-Sleep -Milliseconds 200 }
    return [IntPtr]::Zero
}
function Close-App([System.Diagnostics.Process]$p, [string]$log, [string]$label) {
    if ($p.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32K]::PostMessageW($p.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
    $d = (Get-Date).AddSeconds(15)
    while (-not $p.HasExited -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 100 }
    $p.Refresh()
    Log $log ("{0}: exited={1} exitcode={2}" -f $label, $p.HasExited, $(if ($p.HasExited) { $p.ExitCode } else { "TIMEOUT" }))
    if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
}

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_apiwork"
New-Item -ItemType Directory -Force -Path $work | Out-Null
$dirData = Join-Path $work "g3403-datadir"
New-Item -ItemType Directory -Force -Path $dirData | Out-Null

# ================= G3403 · URL 光标落点与输入 =================
$logA = Join-Path $Evidence "G3403-real-api-caret-click.log"
New-PhaseLog $logA
$app = Start-Process -FilePath $Exe -ArgumentList "-module","api","-size","1280x800","-forcedpi","96","-data-dir",$dirData `
    -RedirectStandardOutput (Join-Path $work "a.out.log") -RedirectStandardError (Join-Path $work "a.err.log") -PassThru
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }
$app.Refresh()
$script:mainHwnd = $hwnd
Log $logA ("hwnd={0} pid={1} owner-verified path={2}" -f $hwnd, $app.Id, $app.Path)
Start-Sleep -Milliseconds 900
Shot "g3403-01-startup" $hwnd $logA
# URL 条命中点（day-v25 实证坐标 455 72）。
ClickClient $hwnd 455 72
Start-Sleep -Milliseconds 300
Log $logA "URL bar clicked at client (455,72)"
Shot "g3403-02-url-focused" $hwnd $logA
foreach ($c in "v32".ToCharArray()) { Char $hwnd $c }
Log $logA "typed 'v32' via WM_CHAR (3 chars)"
# URL 中部再点击（client x≈530），记录光标落点后继续输入。
ClickClient $hwnd 530 72
Start-Sleep -Milliseconds 250
Log $logA "URL bar clicked mid-position at client (530,72) — caret should move into text"
Shot "g3403-03-caret-mid" $hwnd $logA
foreach ($c in "-本地".ToCharArray()) { Char $hwnd $c }
Log $logA "typed '-本地' via WM_CHAR (3 chars incl CJK)"
Shot "g3403-04-after-input" $hwnd $logA
Close-App $app $logA "G3403"
Log $logA "PHASE-G3403 COMPLETE"

# ================= G3404 · Home/End/方向/Delete 编辑 =================
$logB = Join-Path $Evidence "G3404-real-api-keyedit.log"
New-PhaseLog $logB
$dirData2 = Join-Path $work "g3404-datadir"
New-Item -ItemType Directory -Force -Path $dirData2 | Out-Null
$app2 = Start-Process -FilePath $Exe -ArgumentList "-module","api","-size","1280x800","-forcedpi","96","-data-dir",$dirData2 `
    -RedirectStandardOutput (Join-Path $work "b.out.log") -RedirectStandardError (Join-Path $work "b.err.log") -PassThru
$hwnd2 = Wait-Window $app2 20
if ($hwnd2 -eq [IntPtr]::Zero) { throw "窗口未出现" }
$app2.Refresh()
Log $logB ("hwnd={0} pid={1}" -f $hwnd2, $app2.Id)
Start-Sleep -Milliseconds 900
ClickClient $hwnd2 455 72
Start-Sleep -Milliseconds 300
$seed = "http://127.0.0.1:7/api/混合路径"
foreach ($c in $seed.ToCharArray()) { Char $hwnd2 $c }
Log $logB ("seeded URL text via WM_CHAR ({0} chars incl CJK)" -f $seed.Length)
Shot "g3404-01-seeded" $hwnd2 $logB
VKey $hwnd2 0x24
Log $logB "VK_HOME (0x24) — caret to start"
VKey $hwnd2 0x2E
Log $logB "VK_DELETE (0x2E) — delete first char"
VKey $hwnd2 0x23
Log $logB "VK_END (0x23) — caret to end"
VKey $hwnd2 0x25
Log $logB "VK_LEFT (0x25) — caret left one"
Char $hwnd2 0x58   # 'X'
Log $logB "typed 'X' at caret"
Shot "g3404-02-after-keys" $hwnd2 $logB
VKey $hwnd2 0x27
Log $logB "VK_RIGHT (0x27) — caret right"
Shot "g3404-03-final" $hwnd2 $logB
Close-App $app2 $logB "G3404"
Log $logB "PHASE-G3404 COMPLETE"
Write-Host "DRIVER COMPLETE"
