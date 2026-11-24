# day-v21 G4 · API URL 实际键盘编辑与重开（真机 PostMessage 键盘路径）
param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][string]$State, [Parameter(Mandatory)][string]$Evidence, [Parameter(Mandatory)][string]$Repo)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W21G4 {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W21G4]::SetProcessDPIAware()
function Log([string]$m) { $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $m); $line | Tee-Object -FilePath (Join-Path $Evidence "driver.log") -Append | Out-Null; Write-Host $line }
function Shot([string]$name, [IntPtr]$hwnd) {
    try {
        [void][W21G4]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W21G4+RECT
        [void][W21G4]::GetWindowRect($hwnd, [ref]$r)
        $wd = $r.R - $r.L; $ht = $r.B - $r.T
        $bmp = New-Object System.Drawing.Bitmap($wd, $ht)
        $g = [System.Drawing.Graphics]::FromImage($bmp)
        $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size)
        $g.Dispose()
        $bmp.Save((Join-Path $Evidence "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
        $bmp.Dispose()
        Log "shot $name ${wd}x${ht}"
    } catch { Log "shot $name failed: $($_.Exception.Message)" }
}
function ClickClient([IntPtr]$h, [int]$x, [int]$y) { $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF)); [void][W21G4]::PostMessageW($h, 0x0201, [IntPtr]1, $lp); Start-Sleep -Milliseconds 80; [void][W21G4]::PostMessageW($h, 0x0202, [IntPtr]0, $lp); Start-Sleep -Milliseconds 300 }
function Key([IntPtr]$h, [uint16]$vk) { [void][W21G4]::PostMessageW($h, 0x0100, [IntPtr]$vk, [IntPtr]::Zero); Start-Sleep -Milliseconds 40 }
function Char([IntPtr]$h, [char]$c) { [void][W21G4]::PostMessageW($h, 0x0102, [IntPtr]$c, [IntPtr]::Zero); Start-Sleep -Milliseconds 25 }
function TypeText([IntPtr]$h, [string]$s) { foreach ($c in $s.ToCharArray()) { Char $h $c } ; Start-Sleep -Milliseconds 250 }
function Wait-File([string]$p, [int]$s) { $d = (Get-Date).AddSeconds($s); while ((Get-Date) -lt $d) { if (Test-Path $p) { return $true }; Start-Sleep -Milliseconds 200 }; return $false }
function Wait-Window([System.Diagnostics.Process]$p, [int]$s) { $d = (Get-Date).AddSeconds($s); while ((Get-Date) -lt $d) { $p.Refresh(); if ($p.MainWindowHandle -ne [IntPtr]::Zero) { return $p.MainWindowHandle }; Start-Sleep -Milliseconds 200 }; return [IntPtr]::Zero }
New-Item -ItemType Directory -Force -Path $Evidence | Out-Null

# 夹具（echo + creds）
$env:DAY21_SERVE = "1"; $env:DAY21_STATE = $State
$fx = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestDayV21G2Serve","-count","1","-v","-timeout","10m" -WorkingDirectory $Repo -RedirectStandardOutput (Join-Path $Evidence "fixture.log") -RedirectStandardError (Join-Path $Evidence "fixture.err") -PassThru -WindowStyle Hidden
if (-not (Wait-File $State 90)) { throw "夹具未就绪" }
$st = Get-Content $State -Raw | ConvertFrom-Json
Log "fixture up echo=$($st.echoURL)"

$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","api","-size","1280x800","-forcedpi","96" -RedirectStandardOutput (Join-Path $Evidence "app.log") -RedirectStandardError (Join-Path $Evidence "app.err") -PassThru
Log "app pid=$($app.Id)"
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }
Start-Sleep -Milliseconds 800
Shot "01-api-start" $hwnd

# URL 中部点击（点击 URL 条中部 → 光标定位）→ End → Backspace 清空 → 键入请求 1（含中文与转义参数）
ClickClient $hwnd 455 72
Start-Sleep -Milliseconds 300
Key $hwnd 0x23  # End
for ($i = 0; $i -lt 40; $i++) { Key $hwnd 0x08 }  # Backspace 清空
Start-Sleep -Milliseconds 200
$url1 = $st.echoURL + "/day21-g4-a?名=值&esc=%2F"
TypeText $hwnd $url1
Shot "02-url1-typed" $hwnd
Log "url1 typed (中文+转义参数)"
# 发送
ClickClient $hwnd 637 72
Start-Sleep -Seconds 2
Shot "03-sent-r1" $hwnd
Log "r1 sent"
# 保存请求 1
ClickClient $hwnd 715 72
Start-Sleep -Milliseconds 600
Log "r1 saved"

# 新建请求 2（同名"day21-g4"族、不同 ID）
ClickClient $hwnd 54 227
Start-Sleep -Milliseconds 500
ClickClient $hwnd 455 72
Start-Sleep -Milliseconds 300
Key $hwnd 0x23
for ($i = 0; $i -lt 40; $i++) { Key $hwnd 0x08 }
$url2 = $st.echoURL + "/day21-g4-b"
TypeText $hwnd $url2
ClickClient $hwnd 637 72
Start-Sleep -Seconds 2
Shot "04-sent-r2" $hwnd
ClickClient $hwnd 715 72
Start-Sleep -Milliseconds 600
Log "r2 saved"

# 关窗重开
$apiJson = Join-Path $st.dataDir "api.json"
if (Test-Path $apiJson) {
    Copy-Item $apiJson (Join-Path $Evidence "api.json") -Force
    Log ("api.json sha256=" + (Get-FileHash $apiJson -Algorithm SHA256).Hash.ToLower())
}
Stop-Process -Id $app.Id -Force
Start-Sleep -Milliseconds 800
$app2 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","api","-size","1280x800","-forcedpi","96" -RedirectStandardOutput (Join-Path $Evidence "app2.log") -RedirectStandardError (Join-Path $Evidence "app2.err") -PassThru
$hwnd2 = Wait-Window $app2 20
Start-Sleep -Milliseconds 1500
Shot "06-reopened" $hwnd2
Log "reopened (侧栏应含两条 day21-g4 请求)"
Set-Content -Path $st.stopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while (-not $fx.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
Get-Content (Join-Path $Evidence "fixture.log") | Select-String "回环实收" | ForEach-Object { Log "fixture: $_" }
Log "DRIVER COMPLETE"
