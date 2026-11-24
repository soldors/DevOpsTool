# day-v18 G5 · 实际审计检索与系统摘要复制（真实剪贴板 + 独立进程读回）
param(
    [Parameter(Mandatory)][string]$Exe,
    [Parameter(Mandatory)][string]$State,
    [Parameter(Mandatory)][string]$Evidence,
    [Parameter(Mandatory)][string]$Repo
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes
Add-Type @"
using System;
using System.Runtime.InteropServices;
public class W5 {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
    [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint dx, uint dy, uint d, UIntPtr e);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindowW(string cls, string title);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindowExW(IntPtr parent, IntPtr after, string cls, string title);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W5]::SetProcessDPIAware()

function Wait-SaveDialog([int]$sec) {
    $dead = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $dead) {
        $h = [W5]::FindWindowW("#32770", $null)
        while ($h -ne [IntPtr]::Zero) {
            $el = [System.Windows.Automation.AutomationElement]::FromHandle($h)
            if ($el.Current.Name -like "*下载文件*") { return $el }
            $h = [W5]::FindWindowExW([IntPtr]::Zero, $h, "#32770", $null)
        }
        Start-Sleep -Milliseconds 100
    }
    return $null
}
function Finish-SaveDialog([string]$phase, [string]$target) {
    $dlg = Wait-SaveDialog 6
    if ($dlg -eq $null) { Log "${phase}: dialog auto-returned"; return }
    Log "${phase}: dialog open - driving save"
    $edit = $dlg.FindFirst([System.Windows.Automation.TreeScope]::Descendants,
        (New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Edit)))
    if ($edit -ne $null) {
        ($edit.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern)).SetValue($target)
    }
    $b = $dlg.FindFirst([System.Windows.Automation.TreeScope]::Descendants,
        (New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, "保存(&S)")))
    if ($b -eq $null) { $b = $dlg.FindFirst([System.Windows.Automation.TreeScope]::Descendants,
        (New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, "保存"))) }
    if ($b -ne $null) {
        $r = $b.Current.BoundingRectangle
        [void][W5]::SetCursorPos([int]($r.X + $r.Width / 2), [int]($r.Y + $r.Height / 2))
        Start-Sleep -Milliseconds 100
        [void][W5]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero)
        [void][W5]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero)
        Log "${phase}: save clicked"
    } else { Log "${phase}: save button not found" }
}
function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    $line | Tee-Object -FilePath (Join-Path $Evidence "driver.log") -Append | Out-Null
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd) {
    [void][W5]::SetForegroundWindow($hwnd)
    Start-Sleep -Milliseconds 150
    $r = New-Object W5+RECT
    [void][W5]::GetWindowRect($hwnd, [ref]$r)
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
    [void][W5]::PostMessageW($hwnd, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W5]::PostMessageW($hwnd, 0x0202, [IntPtr]0, $lp)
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

# ---- 夹具（SSH + 下载文件） ----
$fixtureLog = Join-Path $Evidence "fixture-run.log"
$env:DAY18_SERVE = "1"
$env:DAY18_STATE = $State
$fxProc = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestDayV18G1Serve","-count","1","-v","-timeout","12m" `
    -WorkingDirectory $Repo -RedirectStandardOutput $fixtureLog -RedirectStandardError (Join-Path $Evidence "fixture-run.err") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $State 90)) { throw "夹具 90s 未产出状态文件" }
$st = Get-Content $State -Raw | ConvertFrom-Json
Log "fixture up ssh=$($st.Host):$($st.Port)"

# ---- 第一实例：SSH 连接 + 完成一次下载（生成审计） ----
$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.DataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $Evidence "app-run.log") -RedirectStandardError (Join-Path $Evidence "app-run.err") -PassThru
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
Start-Sleep -Milliseconds 3500
ClickClient $hwnd 1208 230
Start-Sleep -Milliseconds 400
ClickClient $hwnd 1208 230
Start-Sleep -Milliseconds 400
ClickClient $hwnd 1208 230
Finish-SaveDialog "G5" (Join-Path $Evidence "day18-g1.log")
Start-Sleep -Seconds 4
Shot "01-download-done" $hwnd
# 复制前清空剪贴板基线
Set-Clipboard -Value "G5-BASELINE-EMPTY"
Log "clipboard baseline set"
# 关窗（数据落盘）
[void][W5]::PostMessageW($hwnd, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
$dead = (Get-Date).AddSeconds(15)
while (-not $app.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 200 }
Log "instance-1 exited=$($app.HasExited) code=$($app.ExitCode)"
$hist = Join-Path $st.DataDir "history.jsonl"
if (Test-Path $hist) {
    Copy-Item $hist (Join-Path $Evidence "history.jsonl") -Force
    Log ("history records: " + (Get-Content $hist | Measure-Object -Line).Lines)
} else { Log "no history.jsonl after close" }

# ---- 第二实例：审计模块重开 → 检索 → 详情 → 复制摘要 ----
$app2 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.DataDir,"-module","audit","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $Evidence "app-run2.log") -RedirectStandardError (Join-Path $Evidence "app-run2.err") -PassThru
Log "audit instance pid=$($app2.Id)"
$hwnd2 = Wait-Window $app2 20
if ($hwnd2 -eq [IntPtr]::Zero) { throw "审计窗口未出现" }
Start-Sleep -Milliseconds 1500
Shot "02-audit-reopened" $hwnd2
# 检索（点击搜索框 → 输入 sftp）
ClickClient $hwnd2 110 78
Start-Sleep -Milliseconds 300
foreach ($ch in "sftp".ToCharArray()) { [void][W5]::PostMessageW($hwnd2, 0x0102, [IntPtr][char]$ch, [IntPtr]::Zero); Start-Sleep -Milliseconds 30 }
Start-Sleep -Milliseconds 500
Shot "03-searched" $hwnd2
Log "searched sftp"
# 行 1 → 详情
ClickClient $hwnd2 620 155
Start-Sleep -Milliseconds 700
Shot "04-detail-open" $hwnd2
Log "detail opened"
# 复制摘要（详情抽屉右上按钮）
ClickClient $hwnd2 1155 73
Start-Sleep -Milliseconds 700
Shot "05-copied" $hwnd2
$clip = Get-Clipboard -Raw
Log "clipboard readback: $clip"
$clip | Set-Content (Join-Path $Evidence "clipboard.txt") -Encoding UTF8
if ($clip -like "审计 *") { Log "CLIPBOARD OK (审计摘要格式)" } else { Log "CLIPBOARD unexpected" }

# ---- 收尾 ----
Stop-Process -Id $app2.Id -Force
Set-Content -Path $st.StopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while (-not $fxProc.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
Log "fixture exited=$($fxProc.HasExited) code=$($fxProc.ExitCode)"
Log "DRIVER COMPLETE"
