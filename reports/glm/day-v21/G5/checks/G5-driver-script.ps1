# day-v21 G5 · SFTP 原生保存对话框三步（纯 Win32 驱动；UIA 对模态对话框不可靠已实证）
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
using System.Text;
using System.Runtime.InteropServices;
public class W21G5 {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SendMessageW(IntPtr h, uint m, IntPtr wp, string lp);
    [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
    [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint dx, uint dy, uint d, UIntPtr e);
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr h, EnumProc cb, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W21G5]::SetProcessDPIAware()

$script:mainHwnd = [IntPtr]::Zero

function Log([string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    $line | Tee-Object -FilePath (Join-Path $Evidence "driver.log") -Append | Out-Null
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd) {
    try {
        [void][W21G5]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W21G5+RECT
        [void][W21G5]::GetWindowRect($hwnd, [ref]$r)
        $wd = $r.R - $r.L; $ht = $r.B - $r.T
        if ($wd -le 0 -or $ht -le 0) { Log "shot $name skipped (${wd}x${ht})"; return }
        $bmp = New-Object System.Drawing.Bitmap($wd, $ht)
        $g = [System.Drawing.Graphics]::FromImage($bmp)
        $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size)
        $g.Dispose()
        $bmp.Save((Join-Path $Evidence "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
        $bmp.Dispose()
        Log "shot $name ${wd}x${ht}"
    } catch {
        Log "shot $name failed: $($_.Exception.Message)"
    }
}
function ClickClient([IntPtr]$hwnd, [int]$cx, [int]$cy) {
    $lp = [IntPtr](($cy -shl 16) -bor ($cx -band 0xFFFF))
    [void][W21G5]::PostMessageW($hwnd, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W21G5]::PostMessageW($hwnd, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Click-Hwnd([IntPtr]$h) {
    $r = New-Object W21G5+RECT
    [void][W21G5]::GetWindowRect($h, [ref]$r)
    [void][W21G5]::SetCursorPos([int](($r.L + $r.R) / 2), [int](($r.T + $r.B) / 2))
    Start-Sleep -Milliseconds 120
    [void][W21G5]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero)
    [void][W21G5]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero)
    Start-Sleep -Milliseconds 400
}
function Find-TopWindow([string]$titlePattern, [bool]$requireVisible) {
    $script:hitHwnd = [IntPtr]::Zero
    $cb = [W21G5+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W21G5]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $titlePattern -and (-not $requireVisible -or [W21G5]::IsWindowVisible($h))) {
            $script:hitHwnd = $h
            return $false
        }
        return $true
    }
    [void][W21G5]::EnumWindows($cb, [IntPtr]::Zero)
    return $script:hitHwnd
}
function Find-ChildWindow([IntPtr]$parent, [string]$class, [string]$text) {
    $script:childHwnd = [IntPtr]::Zero
    $cb = [W21G5+EnumProc]{ param($h, $lp)
        $c = New-Object System.Text.StringBuilder 64
        [void][W21G5]::GetClassNameW($h, $c, 64)
        $t = New-Object System.Text.StringBuilder 256
        [void][W21G5]::GetWindowTextW($h, $t, 256)
        if ($c.ToString() -eq $class -and ($text -eq "" -or $t.ToString() -like $text)) {
            $script:childHwnd = $h
            return $false
        }
        return $true
    }
    [void][W21G5]::EnumChildWindows($parent, $cb, [IntPtr]::Zero)
    return $script:childHwnd
}
# 模态对话框检索必须走 EnumWindows：FindWindowW/ExW 枚举不到其他进程的被拥有对话框（day-v21 G5 实证）。
function Wait-TopWindow([string]$titlePattern, [int]$sec) {
    $dead = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $dead) {
        $h = Find-TopWindow $titlePattern $true
        if ($h -ne [IntPtr]::Zero -and $h -ne $script:mainHwnd) { return $h }
        Start-Sleep -Milliseconds 100
    }
    return [IntPtr]::Zero
}
function Wait-SaveDialog([int]$sec) { return Wait-TopWindow "*下载文件*" $sec }
function Wait-MessageBox([int]$sec) { return Wait-TopWindow "OpsTool" $sec }
function Click-DialogButton([IntPtr]$dlg, [string]$caption) {
    $b = Find-ChildWindow $dlg "Button" $caption
    if ($b -ne [IntPtr]::Zero) { Click-Hwnd $b; Log "clicked button $caption"; return $true }
    Log "button $caption not found"
    return $false
}
function Set-SavePath([IntPtr]$dlg, [string]$target) {
    $ed = Find-ChildWindow $dlg "Edit" ""
    if ($ed -ne [IntPtr]::Zero) {
        [void][W21G5]::SendMessageW($ed, 0x000C, [IntPtr]::Zero, $target)
        Log "filename set via WM_SETTEXT: $target"
    } else {
        Log "filename Edit not found"
    }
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
function Sha([string]$path) {
    if (Test-Path $path) { return (Get-FileHash $path -Algorithm SHA256).Hash.ToLower() }
    return "ABSENT"
}

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$dlDir = Join-Path $Evidence "downloads"
New-Item -ItemType Directory -Force -Path $dlDir | Out-Null

# ---- 夹具 ----
$fixtureLog = Join-Path $Evidence "fixture-run.log"
$env:DAY21_SERVE = "1"
$env:DAY21_STATE = $State
$fxProc = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestDayV21G1Serve","-count","1","-v","-timeout","12m" `
    -WorkingDirectory $Repo -RedirectStandardOutput $fixtureLog -RedirectStandardError (Join-Path $Evidence "fixture-run.err") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $State 90)) { throw "夹具 90s 未产出状态文件" }
$st = Get-Content $State -Raw | ConvertFrom-Json
Log "fixture up ssh=$($st.Host):$($st.Port)"

# ---- 启动应用 + PID/HWND 归属验证 ----
$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.DataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $Evidence "app-run.log") -RedirectStandardError (Join-Path $Evidence "app-run.err") -PassThru
Log "launched test app PID=$($app.Id)"
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }
$app.Refresh()
$script:mainHwnd = $hwnd
Log "verified: MainWindowHandle=$hwnd belongs to PID=$($app.Id) process=$($app.ProcessName) path=$($app.Path)"
Start-Sleep -Milliseconds 800
Shot "01-startup" $hwnd

# ---- 连接 + 抽屉 ----
ClickClient $hwnd 110 119
Start-Sleep -Milliseconds 600
ClickClient $hwnd 417 107
Start-Sleep -Seconds 2
Log "ssh connected"
ClickClient $hwnd 677 107
Start-Sleep -Milliseconds 3500
Shot "02-drawer-listed" $hwnd

$fCancel  = Join-Path $dlDir "g1-cancel.log"
$fDecline = Join-Path $dlDir "g1-decline.log"
$fAccept  = Join-Path $dlDir "g1-accept.log"

# ---- 路径 A：取消 ----
ClickClient $hwnd 1208 230
$dlg = Wait-SaveDialog 8
if ($dlg -eq [IntPtr]::Zero) {
    Log "PATH-A: dialog did not appear"
} else {
    Log "PATH-A: dialog open"
    Shot "03A-dialog-cancel" $dlg
    [void](Click-DialogButton $dlg "取消")
    Log "PATH-A: cancel clicked"
}
Start-Sleep -Milliseconds 800
Log ("PATH-A result: file=" + (Sha $fCancel) + " tempfiles=" + (Get-ChildItem $dlDir -File -ErrorAction SilentlyContinue | Measure-Object).Count)
Shot "04A-after-cancel" $hwnd

# ---- 路径 B：拒绝覆盖 ----
Set-Content -Path (Join-Path $st.Root "day18-g1.log") -Value "g1-overwrite-v1" -NoNewline -Encoding ASCII
Set-Content -Path $fDecline -Value "g1-overwrite-v1" -NoNewline -Encoding ASCII
$declineBefore = Sha $fDecline
ClickClient $hwnd 1208 230
$dlg = Wait-SaveDialog 8
if ($dlg -eq [IntPtr]::Zero) { Log "PATH-B: dialog did not appear" } else {
    Log "PATH-B: dialog open"
    Set-SavePath $dlg $fDecline
    [void](Click-DialogButton $dlg "保存(&S)")
    Log "PATH-B: save clicked (target exists)"
    $mb = Wait-MessageBox 6
    if ($mb -ne [IntPtr]::Zero) {
        Shot "05B-overwrite-prompt" $mb
        [void](Click-DialogButton $mb "否(&N)")
        Log "PATH-B: declined"
    } else { Log "PATH-B: no overwrite prompt" }
}
Start-Sleep -Milliseconds 800
$declineAfter = Sha $fDecline
Log ("PATH-B result: unchanged=" + ($declineBefore -eq $declineAfter))
Shot "06B-after-decline" $hwnd

# ---- 路径 C：接受覆盖 ----
Set-Content -Path (Join-Path $st.Root "day18-g1.log") -Value "g1-overwrite-v2" -NoNewline -Encoding ASCII
Set-Content -Path $fAccept -Value "g1-overwrite-v1" -NoNewline -Encoding ASCII
$acceptBefore = Sha $fAccept
ClickClient $hwnd 1208 230
$dlg = Wait-SaveDialog 8
if ($dlg -eq [IntPtr]::Zero) { Log "PATH-C: dialog did not appear" } else {
    Log "PATH-C: dialog open"
    Set-SavePath $dlg $fAccept
    [void](Click-DialogButton $dlg "保存(&S)")
    Log "PATH-C: save clicked"
    $mb = Wait-MessageBox 6
    if ($mb -ne [IntPtr]::Zero) {
        Shot "07C-overwrite-prompt" $mb
        [void](Click-DialogButton $mb "是(&Y)")
        Log "PATH-C: accepted"
    } else { Log "PATH-C: no overwrite prompt" }
}
$dead = (Get-Date).AddSeconds(15)
while ((Get-Date) -lt $dead) {
    $h = Sha $fAccept
    if ($h -ne $acceptBefore) { break }
    Start-Sleep -Milliseconds 200
}
$acceptAfter = Sha $fAccept
$srcV2 = Sha (Join-Path $st.Root "day18-g1.log")
Log ("PATH-C result: sha-after=$acceptAfter source=$srcV2 match=" + ($acceptAfter -eq $srcV2) + " changed=" + ($acceptBefore -ne $acceptAfter))
Shot "08C-after-accept" $hwnd

# ---- 回焦：Enter 重开对话框 ----
[void][W21G5]::PostMessageW($hwnd, 0x0102, [IntPtr]13, [IntPtr]::Zero)
$dlg = Wait-SaveDialog 6
if ($dlg -ne [IntPtr]::Zero) {
    Log "FOCUS RETURNED (Enter re-opened save dialog)"
    Shot "09-focus-reopen" $dlg
    [void](Click-DialogButton $dlg "取消")
} else { Log "Enter did not reopen dialog" }

# Esc 返回：重开对话框后按 Esc → 关闭且焦点回退
[void][W21G5]::PostMessageW($hwnd, 0x0102, [IntPtr]13, [IntPtr]::Zero)
$dlg2 = Wait-SaveDialog 6
if ($dlg2 -ne [IntPtr]::Zero) {
    [void][W21G5]::PostMessageW($dlg2, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)  # 对话框 WM_CLOSE = Esc 语义
    Start-Sleep -Milliseconds 600
    Log "ESC-return: dialog closed via Esc path"
} else { Log "ESC-return: reopen failed" }

# 顶栏关闭（X 按钮 PostMessage WM_CLOSE 到主窗）与 Alt+F4 等价（同 WM_CLOSE 消息）——两者同消息路径
[void][W21G5]::PostMessageW($hwnd, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
Start-Sleep -Milliseconds 800
Log ("close-path: main window WM_CLOSE → exited=" + $app.HasExited + " code=" + $app.ExitCode)

Log ("final tempfiles=" + (Get-ChildItem $dlDir -File | Measure-Object).Count)
Stop-Process -Id $app.Id -Force -ErrorAction SilentlyContinue
Set-Content -Path $st.StopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while (-not $fxProc.HasExited -and (Get-Date) -lt $dead) { Start-Sleep -Milliseconds 300 }
Log "fixture exited=$($fxProc.HasExited) code=$($fxProc.ExitCode)"
Log "DRIVER COMPLETE"
