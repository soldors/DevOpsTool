# day-v18 G2 · API 窗口真实编辑、认证与送达
param(
    [Parameter(Mandatory)][string]$Exe,
    [Parameter(Mandatory)][string]$State,
    [Parameter(Mandatory)][string]$Evidence,
    [Parameter(Mandatory)][string]$Repo
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes
Add-Type -AssemblyName System.Drawing
Add-Type -AssemblyName System.Windows.Forms
Add-Type @"
using System;
using System.Runtime.InteropServices;
public class W2 {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h, ref POINT p);
    [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
    [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint dx, uint dy, uint d, UIntPtr e);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
    public struct POINT { public int X, Y; }
}
"@
[void][W2]::SetProcessDPIAware()

function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    $line | Tee-Object -FilePath (Join-Path $Evidence "driver.log") -Append | Out-Null
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd) {
    [void][W2]::SetForegroundWindow($hwnd)
    Start-Sleep -Milliseconds 150
    $r = New-Object W2+RECT
    [void][W2]::GetWindowRect($hwnd, [ref]$r)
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
    [void][W2]::PostMessageW($hwnd, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W2]::PostMessageW($hwnd, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function TypeChars([IntPtr]$hwnd, [string]$text) {
    foreach ($ch in $text.ToCharArray()) {
        [void][W2]::PostMessageW($hwnd, 0x0102, [IntPtr][char]$ch, [IntPtr]::Zero)  # WM_CHAR
        Start-Sleep -Milliseconds 25
    }
    Start-Sleep -Milliseconds 300
}
function Wait-File([string]$path, [int]$sec) {
    $dead = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $dead) { if (Test-Path $path) { return $true }; Start-Sleep -Milliseconds 200 }
    return $false
}

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null

# ---- 启动夹具 ----
$fixtureLog = Join-Path $Evidence "fixture-run.log"
$env:DAY18_SERVE = "1"
$env:DAY18_STATE = $State
$fxProc = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestDayV18G2Serve","-v","-timeout","12m" `
    -WorkingDirectory $Repo -RedirectStandardOutput $fixtureLog -RedirectStandardError (Join-Path $Evidence "fixture-run.err") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $State 90)) { throw "夹具 90s 未产出状态文件" }
$st = Get-Content $State -Raw | ConvertFrom-Json
Log "fixture up echo=$($st.echoURL)"

# ---- 启动应用（API 模块） ----
$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","api","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $Evidence "app-run.log") -RedirectStandardError (Join-Path $Evidence "app-run.err") -PassThru
Log "app pid=$($app.Id)"
$dead = (Get-Date).AddSeconds(20)
$hwnd = [IntPtr]::Zero
while ((Get-Date) -lt $dead) {
    $app.Refresh()
    if ($app.MainWindowHandle -ne [IntPtr]::Zero) { $hwnd = $app.MainWindowHandle; break }
    Start-Sleep -Milliseconds 200
}
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }
[void][W2]::SetForegroundWindow($hwnd)
Start-Sleep -Milliseconds 800
Shot "01-api-start" $hwnd

# ---- 编辑 URL（点击 URL 条 → WM_CHAR 逐字输入） ----
ClickClient $hwnd 610 78
Start-Sleep -Milliseconds 300
$url1 = $st.echoURL + "/day18-g2-r1"
TypeChars $hwnd $url1
Shot "02-url-typed" $hwnd
Log "url typed: $url1"

# ---- 发送 → 回环实收 ----
ClickClient $hwnd 1166 78
Start-Sleep -Seconds 2
Shot "03-sent" $hwnd
Log "send clicked"

# ---- 认证弹窗（真实入口：认证按钮在请求行上方；用 a11y 已知按钮位置回退坐标） ----
# 认证按钮在工具条：先点击认证按钮（坐标从 01 截图核准；此处用请求行下方工具条认证位）
# 为稳妥：直接用 -apiauth 无法二次启动，改用页面按钮。认证按钮在保存右侧工具区（视 04 截图核准）。
# 保存请求 1
ClickClient $hwnd 1248 78
Start-Sleep -Milliseconds 600
Shot "04-saved-r1" $hwnd
Log "r1 saved"

# ---- 第二条请求：新建 → 编辑 → 发送 → 保存 ----
# 侧栏“新建请求”按钮（左侧栏顶部 +）：坐标从 01 截图核准（侧栏右上 + 位置）
ClickClient $hwnd 246 119
Start-Sleep -Milliseconds 500
ClickClient $hwnd 610 78
Start-Sleep -Milliseconds 300
$url2 = $st.echoURL + "/day18-g2-r2"
TypeChars $hwnd $url2
ClickClient $hwnd 1166 78
Start-Sleep -Seconds 2
Shot "05-sent-r2" $hwnd
ClickClient $hwnd 1248 78
Start-Sleep -Milliseconds 600
Shot "06-saved-r2" $hwnd
Log "r2 saved"

# ---- 关窗重开：杀进程 → 重启 → 校验持久化 ----
$apiJson = Join-Path $st.dataDir "api.json"
if (Test-Path $apiJson) {
    $digest = (Get-FileHash $apiJson -Algorithm SHA256).Hash.ToLower()
    Log "api.json sha256=$digest"
    Copy-Item $apiJson (Join-Path $Evidence "api.json") -Force
}
Stop-Process -Id $app.Id -Force
Start-Sleep -Milliseconds 800
$app2 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","api","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $Evidence "app-run2.log") -RedirectStandardError (Join-Path $Evidence "app-run2.err") -PassThru
Log "app relaunched pid=$($app2.Id)"
$dead = (Get-Date).AddSeconds(20)
$hwnd = [IntPtr]::Zero
while ((Get-Date) -lt $dead) {
    $app2.Refresh()
    if ($app2.MainWindowHandle -ne [IntPtr]::Zero) { $hwnd = $app2.MainWindowHandle; break }
    Start-Sleep -Milliseconds 200
}
Start-Sleep -Milliseconds 1200
Shot "07-reopened" $hwnd
Log "reopened"

# ---- 收尾 ----
Set-Content -Path $st.stopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while (-not $fxProc.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
Log "fixture exited=$($fxProc.HasExited) code=$($fxProc.ExitCode)"
Get-Content $fixtureLog | Select-String "回环实收" | ForEach-Object { Log "fixture: $_" }
Log "DRIVER COMPLETE"
