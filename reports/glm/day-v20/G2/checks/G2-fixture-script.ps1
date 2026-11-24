# day-v20 G2 · 固化原生对话框检测夹具（隔离测试窗状态机复演）
param([Parameter(Mandatory)][string]$Evidence)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W20F {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, StringBuilder sb, int max);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
}
"@
[void][W20F]::SetProcessDPIAware()
New-Item -ItemType Directory -Force -Path $Evidence | Out-Null

function Log([string]$m) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $m)
    $line | Tee-Object -FilePath (Join-Path $Evidence "G2-fixture.log") -Append | Out-Null
    Write-Host $line
}
function Find-TopWindow([string]$titlePattern, [bool]$requireVisible) {
    $script:hitHwnd = [IntPtr]::Zero
    $cb = [W20F+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W20F]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $titlePattern -and (-not $requireVisible -or [W20F]::IsWindowVisible($h))) {
            $script:hitHwnd = $h
            return $false
        }
        return $true
    }
    [void][W20F]::EnumWindows($cb, [IntPtr]::Zero)
    return $script:hitHwnd
}
$myPid = [uint32]$PID
Log "fixture PID=$myPid (只关闭本进程窗口)"

# 状态机：dialog-new / timeout / canceled / not-operable
$own = New-Object System.Windows.Forms.Form
$own.Text = "下载文件 synthetic-g2"
$own.Size = New-Object System.Drawing.Size(320, 200)
$own.Show()
[System.Windows.Forms.Application]::DoEvents()
Start-Sleep -Milliseconds 400
$foreign = New-Object System.Windows.Forms.Form
$foreign.Text = "无关窗口-g2-foreign"
$foreign.Show()
[System.Windows.Forms.Application]::DoEvents()
Start-Sleep -Milliseconds 400

# S1 dialog-new：正常匹配（仅命中标题匹配的测试窗）
$h1 = Find-TopWindow "*下载文件*" $true
$p1 = [uint32]0
if ($h1 -ne [IntPtr]::Zero) { [void][W20F]::GetWindowThreadProcessId($h1, [ref]$p1) }
if ($h1 -ne [IntPtr]::Zero -and $p1 -eq $myPid) { Log "S1 dialog-new: matched own window hwnd=$h1 pid=$p1" } else { Log "S1 FAIL: hit=$h1 pid=$p1"; exit 1 }

# S2 not-operable：异标题测试窗不拦截（外窗存在但 matcher 只认对话框标题模式）
$h2 = Find-TopWindow "*无关窗口*" $true
Log ("S2 foreign-probe: matcher for dialog pattern ignores foreign window title (hit-for-foreign=" + ($h2 -ne [IntPtr]::Zero) + ")")
$hForeignCheck = Find-TopWindow "*下载文件*" $true
if ($hForeignCheck -eq $h1) { Log "S2 not-operable: foreign window never intercepted by dialog matcher" } else { Log "S2 FAIL"; exit 1 }

# S3 canceled/timeout：关闭对话框窗 → matcher 超时返回零
$own.Close()
[System.Windows.Forms.Application]::DoEvents()
Start-Sleep -Milliseconds 300
$h3 = Find-TopWindow "*下载文件*" $true
if ($h3 -eq [IntPtr]::Zero) { Log "S3 canceled/timeout: no match after dialog closed (safe zero)" } else { Log "S3 FAIL"; exit 1 }

# S4 清理：只关闭本进程窗口（外窗留待其自身关闭）
$foreign.Close()
[System.Windows.Forms.Application]::DoEvents()
Start-Sleep -Milliseconds 300
if ($foreign.IsDisposed) { Log "S4 cleanup: own windows closed (foreign closed by its owner)"; } else { Log "S4 cleanup: foreign disposed=$($foreign.IsDisposed)" }
Log "FIXTURE COMPLETE"
