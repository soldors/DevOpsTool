# day-v20 G4 · 真实进程挂起传输关窗（后置 stall 协议：列表完成后再挂起新子系统请求）
param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][string]$State, [Parameter(Mandatory)][string]$Evidence, [Parameter(Mandatory)][string]$Repo)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W20G4 {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W20G4]::SetProcessDPIAware()
function Log([string]$m) { $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $m); $line | Tee-Object -FilePath (Join-Path $Evidence "driver.log") -Append | Out-Null; Write-Host $line }
function Shot([string]$name, [IntPtr]$h) {
    try {
        [void][W20G4]::SetForegroundWindow($h); Start-Sleep -Milliseconds 150
        $r = New-Object W20G4+RECT; [void][W20G4]::GetWindowRect($h, [ref]$r)
        $bmp = New-Object System.Drawing.Bitmap(($r.R - $r.L), ($r.B - $r.T))
        $g = [System.Drawing.Graphics]::FromImage($bmp); $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size); $g.Dispose()
        $bmp.Save((Join-Path $Evidence "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png); $bmp.Dispose()
        Log "shot $name"
    } catch { Log "shot $name failed: $($_.Exception.Message)" }
}
function ClickClient([IntPtr]$h, [int]$x, [int]$y) { $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF)); [void][W20G4]::PostMessageW($h, 0x0201, [IntPtr]1, $lp); Start-Sleep -Milliseconds 80; [void][W20G4]::PostMessageW($h, 0x0202, [IntPtr]0, $lp); Start-Sleep -Milliseconds 300 }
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
Log "pending transfer initiated"

[void][W20G4]::PostMessageW($hwnd, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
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
