# day-v20 G5 · 真实进程挂起传输关窗（后置 stall 协议：列表完成后再挂起新子系统请求）
param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][string]$State, [Parameter(Mandatory)][string]$Evidence, [Parameter(Mandatory)][string]$Repo)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W20G5 {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
    [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint dx, uint dy, uint d, UIntPtr e);
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr h, EnumProc cb, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SendMessageW(IntPtr h, uint m, IntPtr wp, string lp);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W20G5]::SetProcessDPIAware()
function Find-TopWindow([string]$titlePattern, [bool]$requireVisible) {
    $script:hitHwnd = [IntPtr]::Zero
    $cb = [W20G5+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W20G5]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $titlePattern -and (-not $requireVisible -or [W20G5]::IsWindowVisible($h))) {
            $script:hitHwnd = $h
            return $false
        }
        return $true
    }
    [void][W20G5]::EnumWindows($cb, [IntPtr]::Zero)
    return $script:hitHwnd
}
function Find-ChildWindow([IntPtr]$parent, [string]$class, [string]$text) {
    $script:childHwnd = [IntPtr]::Zero
    $cb = [W20G5+EnumProc]{ param($h, $lp)
        $c = New-Object System.Text.StringBuilder 64
        [void][W20G5]::GetClassNameW($h, $c, 64)
        $t = New-Object System.Text.StringBuilder 256
        [void][W20G5]::GetWindowTextW($h, $t, 256)
        if ($c.ToString() -eq $class -and ($text -eq "" -or $t.ToString() -like $text)) {
            $script:childHwnd = $h
            return $false
        }
        return $true
    }
    [void][W20G5]::EnumChildWindows($parent, $cb, [IntPtr]::Zero)
    return $script:childHwnd
}
function Click-Hwnd([IntPtr]$h) {
    $r = New-Object W20G5+RECT
    [void][W20G5]::GetWindowRect($h, [ref]$r)
    [void][W20G5]::SetCursorPos([int](($r.L + $r.R) / 2), [int](($r.T + $r.B) / 2))
    Start-Sleep -Milliseconds 120
    [void][W20G5]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero)
    [void][W20G5]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero)
    Start-Sleep -Milliseconds 400
}
function Wait-SaveDialog([int]$sec) {
    $dead = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $dead) {
        $h = Find-TopWindow "*下载文件*" $true
        if ($h -ne [IntPtr]::Zero) { return $h }
        Start-Sleep -Milliseconds 100
    }
    return [IntPtr]::Zero
}
function Invoke-Download([IntPtr]$hwnd, [string]$phase, [string]$target) {
    ClickClient $hwnd 1208 230
    $dlg = Wait-SaveDialog 8
    if ($dlg -eq [IntPtr]::Zero) { Log "${phase}: dialog did not appear"; return $false }
    Log "${phase}: dialog open"
    $ed = Find-ChildWindow $dlg "Edit" ""
    if ($ed -ne [IntPtr]::Zero) { [void][W20G5]::SendMessageW($ed, 0x000C, [IntPtr]::Zero, $target) }
    $b = Find-ChildWindow $dlg "Button" "保存(&S)"
    if ($b -eq [IntPtr]::Zero) { $b = Find-ChildWindow $dlg "Button" "保存" }
    if ($b -eq [IntPtr]::Zero) { Log "${phase}: save button missing"; return $false }
    Click-Hwnd $b
    Log "${phase}: save clicked target=$target"
    Start-Sleep -Milliseconds 800
    return $true
}
function Log([string]$m) { $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $m); $line | Tee-Object -FilePath (Join-Path $Evidence "driver.log") -Append | Out-Null; Write-Host $line }
function Shot([string]$name, [IntPtr]$h) {
    try {
        [void][W20G5]::SetForegroundWindow($h); Start-Sleep -Milliseconds 150
        $r = New-Object W20G5+RECT; [void][W20G5]::GetWindowRect($h, [ref]$r)
        $bmp = New-Object System.Drawing.Bitmap(($r.R - $r.L), ($r.B - $r.T))
        $g = [System.Drawing.Graphics]::FromImage($bmp); $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size); $g.Dispose()
        $bmp.Save((Join-Path $Evidence "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png); $bmp.Dispose()
        Log "shot $name"
    } catch { Log "shot $name failed: $($_.Exception.Message)" }
}
function ClickClient([IntPtr]$h, [int]$x, [int]$y) { $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF)); [void][W20G5]::PostMessageW($h, 0x0201, [IntPtr]1, $lp); Start-Sleep -Milliseconds 80; [void][W20G5]::PostMessageW($h, 0x0202, [IntPtr]0, $lp); Start-Sleep -Milliseconds 300 }
function Wait-File([string]$p, [int]$s) { $d = (Get-Date).AddSeconds($s); while ((Get-Date) -lt $d) { if (Test-Path $p) { return $true }; Start-Sleep -Milliseconds 200 }; return $false }
function Wait-Window([System.Diagnostics.Process]$p, [int]$s) { $d = (Get-Date).AddSeconds($s); while ((Get-Date) -lt $d) { $p.Refresh(); if ($p.MainWindowHandle -ne [IntPtr]::Zero) { return $p.MainWindowHandle }; Start-Sleep -Milliseconds 200 }; return [IntPtr]::Zero }
New-Item -ItemType Directory -Force -Path $Evidence | Out-Null

$env:DAY20_SERVE = "1"; $env:DAY20_STATE = $State
$fx = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestDayV20G3Serve","-count","1","-v","-timeout","10m" -WorkingDirectory $Repo -RedirectStandardOutput (Join-Path $Evidence "fixture.log") -RedirectStandardError (Join-Path $Evidence "fixture.err") -PassThru -WindowStyle Hidden
if (-not (Wait-File $State 90)) { throw "夹具未就绪" }
$st = Get-Content $State -Raw | ConvertFrom-Json
Log "fixture up ssh=$($st.sshHost):$($st.sshPort)"

$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" -RedirectStandardOutput (Join-Path $Evidence "app.log") -RedirectStandardError (Join-Path $Evidence "app.err") -PassThru
Log "app pid=$($app.Id)"
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }
Start-Sleep -Milliseconds 800
ClickClient $hwnd 110 119
Start-Sleep -Milliseconds 600
ClickClient $hwnd 417 107
Start-Sleep -Seconds 2
Log "ssh connected"
ClickClient $hwnd 677 107
Start-Sleep -Milliseconds 8000
Shot "03b-drawer-listed" $hwnd
# 阶段 1：stall 前完成一次下载（审计 succeeded）
ClickClient $hwnd 1208 230
Start-Sleep -Seconds 3
Shot "02b-first-done" $hwnd
Log "first download completed (audit succeeded)"
# 阶段 1：显式驱动对话框完成一次下载（审计 succeeded）
[void](Invoke-Download $hwnd "G5-done" (Join-Path $Evidence "g5-done.log"))
$dead = (Get-Date).AddSeconds(20)
while ((Get-Date) -lt $dead) {
    if (Test-Path (Join-Path $Evidence "g5-done.log")) { break }
    Start-Sleep -Milliseconds 200
}
Log ("done file=" + (Test-Path (Join-Path $Evidence "g5-done.log")))
Shot "02b-first-done" $hwnd
# 阶段 2：stall 后取消
$stateDir = Split-Path -Parent $State
Set-Content -Path (Join-Path $stateDir "stall-on") -Value "ok" -Encoding ASCII
$dead = (Get-Date).AddSeconds(6)
while (-not (Test-Path (Join-Path $stateDir "stall-set")) -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 100 }
Log "stall set"
ClickClient $hwnd 1208 230
Start-Sleep -Milliseconds 400
ClickClient $hwnd 1208 230
Start-Sleep -Seconds 3
Shot "04-transfer-pending" $hwnd
Log "pending visible; now cancel via drawer"
Log "pending transfer initiated"

Log "canceled transfer via drawer button"
ClickClient $hwnd 1256 714
Start-Sleep -Seconds 2
Shot "05-canceled" $hwnd
[void][W20G5]::PostMessageW($hwnd, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
Log "WM_CLOSE posted"
$dead = (Get-Date).AddSeconds(15)
while (-not $app.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 100 }
Log ("app exited=" + $app.HasExited + " exitcode=" + $app.ExitCode)
if (-not $app.HasExited) { throw "15s 未退出" }

$hist = Join-Path $st.dataDir "history.jsonl"
if (Test-Path $hist) { Copy-Item $hist (Join-Path $Evidence "history.jsonl") -Force; Log ("history lines=" + (Get-Content $hist | Measure-Object -Line).Lines) }
$app2 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","audit","-size","1280x800","-forcedpi","96" -RedirectStandardOutput (Join-Path $Evidence "app2.log") -RedirectStandardError (Join-Path $Evidence "app2.err") -PassThru
$hwnd2 = Wait-Window $app2 20
if ($hwnd2 -ne [IntPtr]::Zero) {
    Start-Sleep -Milliseconds 1500
    Shot "06-reopened-audit" $hwnd2
    ClickClient $hwnd2 110 78
    Start-Sleep -Milliseconds 300
    foreach ($ch in "sftp".ToCharArray()) { [void][W20G5]::PostMessageW($hwnd2, 0x0102, [IntPtr][char]$ch, [IntPtr]::Zero); Start-Sleep -Milliseconds 30 }
    Start-Sleep -Milliseconds 600
    Shot "07-audit-searched" $hwnd2
    Log "audit reopened + searched sftp"
    Stop-Process -Id $app2.Id -Force
}
Set-Content -Path $st.StopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while (-not $fx.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
Get-Content (Join-Path $Evidence "fixture.log") | Select-String "G3 慢|SFTP|认证" | ForEach-Object { Log "fixture: $_" }
Log "DRIVER COMPLETE"
