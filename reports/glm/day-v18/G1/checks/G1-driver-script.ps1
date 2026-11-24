# day-v18 G1 · SFTP 原生对话框真前台驱动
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
public class W {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h, ref POINT p);
    [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
    [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint dx, uint dy, uint d, UIntPtr e);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindowW(string cls, string title);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindowExW(IntPtr parent, IntPtr after, string cls, string title);
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, System.Text.StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h, System.Text.StringBuilder sb, int max);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
    public struct POINT { public int X, Y; }
}
"@
[void][W]::SetProcessDPIAware()

function ClickClient([IntPtr]$hwnd, [int]$cx, [int]$cy) {
    # 直投窗口消息（绕开物理光标与前台争用）；坐标 = 客户区逻辑像素
    $lp = [IntPtr](($cy -shl 16) -bor ($cx -band 0xFFFF))
    [void][W]::PostMessageW($hwnd, 0x0201, [IntPtr]1, $lp)  # WM_LBUTTONDOWN
    Start-Sleep -Milliseconds 80
    [void][W]::PostMessageW($hwnd, 0x0202, [IntPtr]0, $lp)  # WM_LBUTTONUP
    Start-Sleep -Milliseconds 300
}
function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    $line | Tee-Object -FilePath (Join-Path $Evidence "driver.log") -Append | Out-Null
    Write-Host $line
}
$script:dlgShotN = 0
function Shot([string]$name, [IntPtr]$hwnd) {
    [void][W]::SetForegroundWindow($hwnd)
    Start-Sleep -Milliseconds 150
    $r = New-Object W+RECT
    [void][W]::GetWindowRect($hwnd, [ref]$r)
    $wd = $r.R - $r.L; $ht = $r.B - $r.T
    $bmp = New-Object System.Drawing.Bitmap($wd, $ht)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size)
    $g.Dispose()
    $bmp.Save((Join-Path $Evidence "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
    $bmp.Dispose()
    Log "shot $name ${wd}x${ht}"
}
function ClickAt([int]$x, [int]$y) {
    [void][W]::SetCursorPos($x, $y)
    Start-Sleep -Milliseconds 120
    [void][W]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero)
    [void][W]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero)
    Start-Sleep -Milliseconds 300
}
function ClientPoint([IntPtr]$hwnd, [int]$cx, [int]$cy) {
    $p = New-Object W+POINT; $p.X = $cx; $p.Y = $cy
    [void][W]::ClientToScreen($hwnd, [ref]$p)
    return $p
}
function FindDialogButton([System.Windows.Automation.AutomationElement]$dlg, [string]$name) {
    $cond = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, $name)
    return $dlg.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $cond)
}
function ClickUia([System.Windows.Automation.AutomationElement]$el) {
    $r = $el.Current.BoundingRectangle
    ClickAt ([int]($r.X + $r.Width / 2)) ([int]($r.Y + $r.Height / 2))
}
function Dump-TopWindows([string]$tag) {
    $lines = New-Object 'System.Collections.Generic.List[string]'
    $cb = [W+EnumProc]{ param($h, $lp)
        if ([W]::IsWindowVisible($h)) {
            $t = New-Object System.Text.StringBuilder 256
            [void][W]::GetWindowTextW($h, $t, 256)
            $c = New-Object System.Text.StringBuilder 64
            [void][W]::GetClassNameW($h, $c, 64)
            $lines.Add(("{0} | {1} | {2}" -f $h.ToString("X"), $c.ToString(), $t.ToString()))
        }
        return $true
    }
    [void][W]::EnumWindows($cb, [IntPtr]::Zero)
    $lines | Set-Content (Join-Path $Evidence "windows-$tag.txt") -Encoding UTF8
    Log ("window dump {0}: {1} visible" -f $tag, $lines.Count)
}
function Wait-SaveDialog([int]$sec = 4) {
    # 应用自定义标题：lpstrTitle = "下载文件 <名>"（wutil.SaveFileEx）
    $dead = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $dead) {
        $h = [W]::FindWindowW("#32770", $null)
        $count = 0
        while ($h -ne [IntPtr]::Zero) {
            $count++
            $t = New-Object System.Text.StringBuilder 256
            [void][W]::GetWindowTextW($h, $t, 256)
            $txt = $t.ToString()
            Log ("  dlg-scan hwnd={0:X} title={1}" -f $h, $txt)
            if ($txt -like "*下载文件*") {
                $script:dlgShotN++
                Shot ("dlg-open-{0}" -f $script:dlgShotN) $hwnd
                return [System.Windows.Automation.AutomationElement]::FromHandle($h)
            }
            $h = [W]::FindWindowExW([IntPtr]::Zero, $h, "#32770", $null)
        }
        if ($count -eq 0) { Log "  dlg-scan: no #32770 windows" }
        Start-Sleep -Milliseconds 100
    }
    Dump-TopWindows "no-savedlg"
    return $null
}

# Invoke-Download: 点行内下载按钮并驱动原生对话框。act: cancel|save|decline|accept
function Invoke-Download([IntPtr]$hwnd, [string]$phase, [string]$target, [string]$act) {
    for ($try = 1; $try -le 3; $try++) {
        ClickClient $hwnd 1208 230
        $dlg = Wait-SaveDialog 5
        if ($dlg -eq $null) {
            Log "$phase try ${try}: dialog not found/closed early"
            continue
        }
        Log "${phase}: dialog appeared (try ${try})"
        Shot "$phase-dialog" $hwnd
        if ($act -eq "cancel") {
            $b = Get-CancelButton $dlg
            if ($b -ne $null) { ClickUia $b; Log "${phase}: cancel clicked" } else { [System.Windows.Forms.SendKeys]::SendWait("{ESC}") }
            Start-Sleep -Milliseconds 600
            return "canceled"
        }
        Set-SavePath $dlg $target
        $save = Get-SaveButton $dlg
        if ($save -eq $null) { Log "${phase}: save button missing"; continue }
        ClickUia $save
        Log "${phase}: save clicked"
        Start-Sleep -Milliseconds 500
        if ($act -eq "save") { return "saved" }
        $mb = Wait-MessageBox 6
        if ($mb -eq $null) { Log "${phase}: no overwrite prompt"; return "no-prompt" }
        Log "${phase}: overwrite prompt"
        Shot "$phase-prompt" $hwnd
        $btn = $null
        if ($act -eq "decline") {
            $btn = FindDialogButton $mb "否(&N)"; if ($btn -eq $null) { $btn = FindDialogButton $mb "否" }
        } else {
            $btn = FindDialogButton $mb "是(&Y)"; if ($btn -eq $null) { $btn = FindDialogButton $mb "是" }
        }
        if ($btn -ne $null) { ClickUia $btn; Log "${phase}: answered $act" } else { Log "${phase}: answer button missing" }
        Start-Sleep -Milliseconds 600
        return "answered"
    }
    return "failed"
}

function Wait-MessageBox([int]$sec) {
    $dead = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $dead) {
        $h = [W]::FindWindowW("#32770", $null)
        while ($h -ne [IntPtr]::Zero) {
            $t = New-Object System.Text.StringBuilder 256
            [void][W]::GetWindowTextW($h, $t, 256)
            if ($t.ToString() -eq "OpsTool") {
                return [System.Windows.Automation.AutomationElement]::FromHandle($h)
            }
            $h = [W]::FindWindowExW([IntPtr]::Zero, $h, "#32770", $null)
        }
        Start-Sleep -Milliseconds 200
    }
    return $null
}
function Set-SavePath($dlg, [string]$target) {
    $edit = $dlg.FindFirst([System.Windows.Automation.TreeScope]::Descendants,
        (New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Edit)))
    if ($edit -ne $null) {
        ($edit.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern)).SetValue($target)
        Log "filename set: $target"
    } else {
        Log "edit not via UIA; SendKeys fallback"
        [System.Windows.Forms.SendKeys]::SendWait($target)
    }
}
function Get-SaveButton($dlg) {
    $b = FindDialogButton $dlg "保存(&S)"
    if ($b -eq $null) { $b = FindDialogButton $dlg "保存" }
    if ($b -eq $null) { $b = FindDialogButton $dlg "Save" }
    return $b
}
function Get-CancelButton($dlg) {
    $b = FindDialogButton $dlg "取消"
    if ($b -eq $null) { $b = FindDialogButton $dlg "Cancel" }
    return $b
}

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$dlDir = Join-Path $Evidence "downloads"
New-Item -ItemType Directory -Force -Path $dlDir | Out-Null

# ---- 启动夹具 ----
$fixtureLog = Join-Path $Evidence "fixture-run.log"
$env:DAY18_SERVE = "1"
$env:DAY18_STATE = $State
$fxProc = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestDayV18G1Serve","-v","-timeout","12m" `
    -WorkingDirectory $Repo -RedirectStandardOutput $fixtureLog -RedirectStandardError (Join-Path $Evidence "fixture-run.err") `
    -PassThru -WindowStyle Hidden
$dead = (Get-Date).AddSeconds(90)
while (-not (Test-Path $State) -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
if (-not (Test-Path $State)) { throw "夹具 90s 未产出状态文件" }
$st = Get-Content $State -Raw | ConvertFrom-Json
Log "fixture up (pid=$($fxProc.Id)) host=$($st.Host) port=$($st.Port)"

# ---- 启动应用 ----
$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.DataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $Evidence "app-run.log") -RedirectStandardError (Join-Path $Evidence "app-run.err") -PassThru
Log "app launched pid=$($app.Id)"
$dead = (Get-Date).AddSeconds(20)
$hwnd = [IntPtr]::Zero
while ((Get-Date) -lt $dead) {
    $app.Refresh()
    if ($app.MainWindowHandle -ne [IntPtr]::Zero) { $hwnd = $app.MainWindowHandle; break }
    Start-Sleep -Milliseconds 200
}
if ($hwnd -eq [IntPtr]::Zero) { throw "应用窗口 20s 未出现" }
[void][W]::SetForegroundWindow($hwnd)
Start-Sleep -Milliseconds 800
$cr = New-Object W+RECT
[void][W]::GetClientRect($hwnd, [ref]$cr)
Log ("client {0}x{1}" -f $cr.R, $cr.B)
Shot "01-startup" $hwnd

# ---- P2 主机行 → 会话 ----
ClickClient $hwnd 110 119
Start-Sleep -Milliseconds 600
Shot "02-host-clicked" $hwnd

# ---- P3 连接 ----
ClickClient $hwnd 417 107
Start-Sleep -Seconds 2
Shot "03-connect-clicked" $hwnd
Log "connect clicked"

# ---- P4 打开文件（SFTP 抽屉） ----
ClickClient $hwnd 677 107
Start-Sleep -Milliseconds 1000
Shot "04-sftp-open" $hwnd

# ---- P5 下载 → 原生对话框 → 取消 ----
[void](Invoke-Download $hwnd "P5-cancel" "" "cancel")
Start-Sleep -Milliseconds 800
Shot "05-after-cancel" $hwnd
$tmpCount = (Get-ChildItem $dlDir -File -ErrorAction SilentlyContinue | Measure-Object).Count
Log "cancel path: files in download dir = $tmpCount"

# ---- P6 下载 → 保存 → 真实传输 ----
$target = Join-Path $dlDir "day18-g1.log"
[void](Invoke-Download $hwnd "P6-save" $target "save")
$dead = (Get-Date).AddSeconds(15)
while ((Get-Date) -lt $dead -and -not (Test-Path $target)) { Start-Sleep -Milliseconds 200 }
if (-not (Test-Path $target)) { throw "下载未产出目标文件" }
Start-Sleep -Milliseconds 800
$sha1 = (Get-FileHash $target -Algorithm SHA256).Hash.ToLower()
$src1 = (Get-FileHash (Join-Path $st.Root "day18-g1.log") -Algorithm SHA256).Hash.ToLower()
Log "P6 SHA256 local=$sha1 source=$src1 match=$($sha1 -eq $src1)"
Shot "06-saved" $hwnd

# ---- P7 覆盖拒绝 ----
$before = (Get-FileHash $target -Algorithm SHA256).Hash.ToLower()
[void](Invoke-Download $hwnd "P7-decline" $target "decline")
Start-Sleep -Milliseconds 800
$after = (Get-FileHash $target -Algorithm SHA256).Hash.ToLower()
Log "P7 decline: sha unchanged=$($before -eq $after)"
Shot "07-after-decline" $hwnd

# ---- P8 覆盖接受（改源） ----
Set-Content -Path (Join-Path $st.Root "day18-g1.log") -Value "day18-g1-content-v2" -NoNewline -Encoding ASCII
[void](Invoke-Download $hwnd "P8-accept" $target "accept")
$dead = (Get-Date).AddSeconds(15)
while ((Get-Date) -lt $dead) {
    $h = (Get-FileHash $target -Algorithm SHA256).Hash.ToLower()
    if ($h -ne $after) { break }
    Start-Sleep -Milliseconds 200
}
$shaV2 = (Get-FileHash $target -Algorithm SHA256).Hash.ToLower()
$srcV2 = (Get-FileHash (Join-Path $st.Root "day18-g1.log") -Algorithm SHA256).Hash.ToLower()
Log "P8 accept: local=$shaV2 source=$srcV2 match=$($shaV2 -eq $srcV2)"
Shot "08-after-accept" $hwnd

# ---- P9 焦点回到下载入口 ----
[void][W]::SetForegroundWindow($hwnd)
Start-Sleep -Milliseconds 400
[System.Windows.Forms.SendKeys]::SendWait("{ENTER}")
$dlg = Wait-SaveDialog 6
if ($dlg -ne $null) {
    Log "FOCUS RETURNED (Enter re-opened save dialog)"
    Shot "09-focus-reopen" $hwnd
    $cancel = Get-CancelButton $dlg
    if ($cancel -ne $null) { ClickUia $cancel } else { [System.Windows.Forms.SendKeys]::SendWait("{ESC}") }
} else {
    Log "Enter did not reopen dialog"
}

# ---- 收尾 ----
$tmpCount = (Get-ChildItem $dlDir -File | Measure-Object).Count
Log "final download dir files = $tmpCount"
Set-Content -Path $st.StopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while (-not $fxProc.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
Log "fixture exited=$($fxProc.HasExited) code=$($fxProc.ExitCode)"
Get-Content $fixtureLog | Select-String "夹具|驱动完成" | ForEach-Object { Log "fixture: $_" }
Log "DRIVER COMPLETE"
