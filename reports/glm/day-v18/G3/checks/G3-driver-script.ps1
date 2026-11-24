# day-v18 G3 · 原生关窗时多个模块资源回收（WM_CLOSE = 顶栏 X / Alt+F4 同路径）
param(
    [Parameter(Mandatory)][string]$Exe,
    [Parameter(Mandatory)][string]$State,
    [Parameter(Mandatory)][string]$Evidence,
    [Parameter(Mandatory)][string]$Repo
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Runtime.InteropServices;
public class W3 {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W3]::SetProcessDPIAware()

function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    $line | Tee-Object -FilePath (Join-Path $Evidence "driver.log") -Append | Out-Null
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd) {
    [void][W3]::SetForegroundWindow($hwnd)
    Start-Sleep -Milliseconds 150
    $r = New-Object W3+RECT
    [void][W3]::GetWindowRect($hwnd, [ref]$r)
    $bmp = New-Object System.Drawing.Bitmap(($r.R - $r.L), ($r.B - $r.T))
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size)
    $g.Dispose()
    $bmp.Save((Join-Path $Evidence "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
    $bmp.Dispose()
    Log "shot $name"
}
function ClickClient([IntPtr]$hwnd, [int]$cx, [int]$cy) {
    $lp = [IntPtr](($cy -shl 16) -bor ($cx -band 0xFFFF))
    [void][W3]::PostMessageW($hwnd, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W3]::PostMessageW($hwnd, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Wait-File([string]$path, [int]$sec) {
    $dead = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $dead) { if (Test-Path $path) { return $true }; Start-Sleep -Milliseconds 200 }
    return $false
}
function Wait-Window([System.Diagnostics.Process]$proc, [int]$sec) {
    $dead = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $dead) {
        $proc.Refresh()
        if ($proc.MainWindowHandle -ne [IntPtr]::Zero) { return $proc.MainWindowHandle }
        Start-Sleep -Milliseconds 200
    }
    return [IntPtr]::Zero
}

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null

# ---- 夹具 ----
$fixtureLog = Join-Path $Evidence "fixture-run.log"
$env:DAY18_SERVE = "1"
$env:DAY18_STATE = $State
$fxProc = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestDayV18G3Serve","-v","-count","1","-timeout","12m" `
    -WorkingDirectory $Repo -RedirectStandardOutput $fixtureLog -RedirectStandardError (Join-Path $Evidence "fixture-run.err") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $State 90)) { throw "夹具 90s 未产出状态文件" }
$st = Get-Content $State -Raw | ConvertFrom-Json
Log "fixture up ssh=$($st.sshHost):$($st.sshPort)"

# ---- 启动应用 → 连接 → 抽屉 → 发起 stall 下载 ----
$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $Evidence "app-run.log") -RedirectStandardError (Join-Path $Evidence "app-run.err") -PassThru
Log "app pid=$($app.Id)"
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }
Start-Sleep -Milliseconds 800
ClickClient $hwnd 110 119
Start-Sleep -Milliseconds 600
ClickClient $hwnd 417 107
Start-Sleep -Seconds 2
Shot "03-connected" $hwnd
Log "ssh connected (pre-confirmed trust)"
ClickClient $hwnd 677 107
Start-Sleep -Milliseconds 3500
Shot "03b-drawer-listed" $hwnd
$stateDir = Split-Path -Parent $State
Set-Content -Path (Join-Path $stateDir "stall-on") -Value "ok" -Encoding ASCII
$dead2 = (Get-Date).AddSeconds(6)
while (-not (Test-Path (Join-Path $stateDir "stall-set")) -and (Get-Date) -lt $dead2) { Start-Sleep -Milliseconds 100 }
Log "stall set for new subsystem requests"
ClickClient $hwnd 1208 230
Start-Sleep -Milliseconds 400
ClickClient $hwnd 1208 230
Start-Sleep -Seconds 3
Shot "04-transfer-pending" $hwnd
Log "stalled transfer initiated (pending)"

# ---- 顶栏关闭（WM_CLOSE 0x0010 = X / Alt+F4 同路径）→ 进程退出码 ----
[void][W3]::PostMessageW($hwnd, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
Log "WM_CLOSE posted"
$dead = (Get-Date).AddSeconds(15)
while (-not $app.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 200 }
Log "app exited=$($app.HasExited) exitcode=$($app.ExitCode)"
if (-not $app.HasExited) { throw "关窗后 15s 未退出" }

# ---- 重开校验数据 ----
$app2 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","audit","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $Evidence "app-run2.log") -RedirectStandardError (Join-Path $Evidence "app-run2.err") -PassThru
Log "relaunched pid=$($app2.Id) (audit 模块校验重开)"
$hwnd2 = Wait-Window $app2 20
if ($hwnd2 -ne [IntPtr]::Zero) {
    Start-Sleep -Milliseconds 1500
    Shot "05-reopened-audit" $hwnd2
    Stop-Process -Id $app2.Id -Force
}

# ---- 收尾 ----
Set-Content -Path $st.stopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while (-not $fxProc.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
Log "fixture exited=$($fxProc.HasExited) code=$($fxProc.ExitCode)"
Get-Content $fixtureLog | Select-String "G3" | ForEach-Object { Log "fixture: $_" }
Log "DRIVER COMPLETE"
