# day-v22 G2 · 真实进程挂起传输关窗（后置 stall 协议：列表完成后再挂起新子系统请求）
param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][string]$State, [Parameter(Mandatory)][string]$Evidence, [Parameter(Mandatory)][string]$Repo)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W22G2 {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr h, EnumProc cb, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SendMessageW(IntPtr h, uint m, IntPtr wp, string lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W22G2]::SetProcessDPIAware()
function Find-TopWindow([string]$titlePattern, [bool]$requireVisible) {
    $script:hitHwnd = [IntPtr]::Zero
    $cb = [W22G2+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W22G2]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $titlePattern -and (-not $requireVisible -or [W22G2]::IsWindowVisible($h))) {
            $script:hitHwnd = $h
            return $false
        }
        return $true
    }
    [void][W22G2]::EnumWindows($cb, [IntPtr]::Zero)
    return $script:hitHwnd
}
function Find-ChildWindow([IntPtr]$parent, [string]$class, [string]$text) {
    $script:childHwnd = [IntPtr]::Zero
    $cb = [W22G2+EnumProc]{ param($h, $lp)
        $c = New-Object System.Text.StringBuilder 64
        [void][W22G2]::GetClassNameW($h, $c, 64)
        $t = New-Object System.Text.StringBuilder 256
        [void][W22G2]::GetWindowTextW($h, $t, 256)
        if ($c.ToString() -eq $class -and ($text -eq "" -or $t.ToString() -like $text)) {
            $script:childHwnd = $h
            return $false
        }
        return $true
    }
    [void][W22G2]::EnumChildWindows($parent, $cb, [IntPtr]::Zero)
    return $script:childHwnd
}
function Click-Hwnd([IntPtr]$h) {
    # BM_CLICK 直发（不依赖前台）
    [void][W22G2]::PostMessageW($h, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 400
}
function Complete-SaveDialog([string]$target) {
    $dead = (Get-Date).AddSeconds(6)
    while ((Get-Date) -lt $dead) {
        $h = Find-TopWindow "*下载文件*" $true
        if ($h -ne [IntPtr]::Zero) {
            $ed = Find-ChildWindow $h "Edit" ""
            if ($ed -ne [IntPtr]::Zero) { [void][W22G2]::SendMessageW($ed, 0x000C, [IntPtr]::Zero, $target) }
            $b = Find-ChildWindow $h "Button" "保存(&S)"
            if ($b -eq [IntPtr]::Zero) { $b = Find-ChildWindow $h "Button" "保存" }
            if ($b -ne [IntPtr]::Zero) { [void][W22G2]::PostMessageW($b, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) }
            Log "save dialog driven (BM_CLICK 保存)"
            Start-Sleep -Milliseconds 1500
            return
        }
        Start-Sleep -Milliseconds 100
    }
    Log "no save dialog to drive"
}
function Log([string]$m) { $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $m); $line | Tee-Object -FilePath (Join-Path $Evidence "driver.log") -Append | Out-Null; Write-Host $line }
function Shot([string]$name, [IntPtr]$h) {
    try {
        [void][W22G2]::SetForegroundWindow($h); Start-Sleep -Milliseconds 150
        $r = New-Object W22G2+RECT; [void][W22G2]::GetWindowRect($h, [ref]$r)
        $bmp = New-Object System.Drawing.Bitmap(($r.R - $r.L), ($r.B - $r.T))
        $g = [System.Drawing.Graphics]::FromImage($bmp); $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size); $g.Dispose()
        $bmp.Save((Join-Path $Evidence "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png); $bmp.Dispose()
        Log "shot $name"
    } catch { Log "shot $name failed: $($_.Exception.Message)" }
}
function Key([IntPtr]$h, [uint16]$vk) { [void][W22G2]::PostMessageW($h, 0x0100, [IntPtr]$vk, [IntPtr]::Zero); Start-Sleep -Milliseconds 40 }
function ClickClient([IntPtr]$h, [int]$x, [int]$y) { $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF)); [void][W22G2]::PostMessageW($h, 0x0201, [IntPtr]1, $lp); Start-Sleep -Milliseconds 80; [void][W22G2]::PostMessageW($h, 0x0202, [IntPtr]0, $lp); Start-Sleep -Milliseconds 300 }
function Wait-File([string]$p, [int]$s) { $d = (Get-Date).AddSeconds($s); while ((Get-Date) -lt $d) { if (Test-Path $p) { return $true }; Start-Sleep -Milliseconds 200 }; return $false }
function Wait-Window([System.Diagnostics.Process]$p, [int]$s) { $d = (Get-Date).AddSeconds($s); while ((Get-Date) -lt $d) { $p.Refresh(); if ($p.MainWindowHandle -ne [IntPtr]::Zero) { return $p.MainWindowHandle }; Start-Sleep -Milliseconds 200 }; return [IntPtr]::Zero }
New-Item -ItemType Directory -Force -Path $Evidence | Out-Null

$env:DAY22_SERVE = "1"; $env:DAY22_STATE = $State
$fx = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestDayV22G3Serve","-count","1","-v","-timeout","10m" -WorkingDirectory $Repo -RedirectStandardOutput (Join-Path $Evidence "fixture.log") -RedirectStandardError (Join-Path $Evidence "fixture.err") -PassThru -WindowStyle Hidden
if (-not (Wait-File $State 90)) { throw "夹具未就绪" }
$st = Get-Content $State -Raw | ConvertFrom-Json
Log "fixture up ssh=$($st.sshHost):$($st.sshPort)"

$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" -RedirectStandardOutput (Join-Path $Evidence "app.log") -RedirectStandardError (Join-Path $Evidence "app.err") -PassThru
Log "app pid=$($app.Id)"
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }

# ---- 慢 API：切 API 模块 → 键入慢端点 → 发送（活动态由服务端 started 计数确认） ----
ClickClient $hwnd 250 23   # API 导航标签
Start-Sleep -Milliseconds 600
ClickClient $hwnd 455 72   # URL 条
Start-Sleep -Milliseconds 300
Key $hwnd 0x23
for ($i = 0; $i -lt 40; $i++) { Key $hwnd 0x08 }
$urlSlow = $st.slowURL + "/day22-g2-slow"
foreach ($c in $urlSlow.ToCharArray()) { [void][W22G2]::PostMessageW($hwnd, 0x0102, [IntPtr][char]$c, [IntPtr]::Zero); Start-Sleep -Milliseconds 20 }
Start-Sleep -Milliseconds 250
ClickClient $hwnd 637 72   # 发送
Start-Sleep -Seconds 2
Shot "02-api-slow-active" $hwnd
Log "slow API sent (in-flight)"
ClickClient $hwnd 355 23   # 回 SSH 导航标签
Start-Sleep -Milliseconds 600

Start-Sleep -Milliseconds 800
ClickClient $hwnd 110 119
Start-Sleep -Milliseconds 600
ClickClient $hwnd 417 107
Start-Sleep -Seconds 2
Log "ssh connected"
ClickClient $hwnd 677 107
Start-Sleep -Milliseconds 8000
Shot "03b-drawer-listed" $hwnd
$stateDir = Split-Path -Parent $State
Set-Content -Path (Join-Path $stateDir "stall-on") -Value "ok" -Encoding ASCII
$dead = (Get-Date).AddSeconds(6)
while (-not (Test-Path (Join-Path $stateDir "stall-set")) -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 100 }
Log "stall set"
ClickClient $hwnd 1208 230
Start-Sleep -Milliseconds 400
ClickClient $hwnd 1208 230
Complete-SaveDialog (Join-Path $Evidence "g2-pending.log")
Start-Sleep -Seconds 3
Shot "04-transfer-pending" $hwnd
Log "pending transfer initiated"

[void][W22G2]::PostMessageW($hwnd, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
Log "WM_CLOSE posted"
$dead = (Get-Date).AddSeconds(15)
while (-not $app.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 100 }
Log ("app exited=" + $app.HasExited + " exitcode=" + $app.ExitCode)
if (-not $app.HasExited) { throw "15s 未退出" }

$app2 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","audit","-size","1280x800","-forcedpi","96" -RedirectStandardOutput (Join-Path $Evidence "app2.log") -RedirectStandardError (Join-Path $Evidence "app2.err") -PassThru
$hwnd2 = Wait-Window $app2 20
if ($hwnd2 -ne [IntPtr]::Zero) { Start-Sleep -Milliseconds 1500; Shot "05-reopened-audit" $hwnd2; Stop-Process -Id $app2.Id -Force }
Set-Content -Path $st.StopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while (-not $fx.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
Get-Content (Join-Path $Evidence "fixture.log") | Select-String "G3 慢|SFTP|认证" | ForEach-Object { Log "fixture: $_" }
Log "DRIVER COMPLETE"
