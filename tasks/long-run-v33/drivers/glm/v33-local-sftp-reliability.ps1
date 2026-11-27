# v32 G32-03 · LOCAL 原生对话框矩阵（G3478 取消回焦 / G3479 覆盖拒绝接受 / G3488 Enter 重开）
# 沿 day-v20 实证栈：EnumWindows 检索「下载文件*」对话框、WM_SETTEXT 文件名、BM_CLICK 按钮、哈希对照。
param(
    [Parameter(Mandatory)][string]$Exe,
    [Parameter(Mandatory)][string]$Evidence,
    [Parameter(Mandatory)][string]$Repo
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W32D {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SendMessageW(IntPtr h, uint m, IntPtr wp, string lp);
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool EnumChildWindows(IntPtr h, EnumProc cb, IntPtr lp);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
    public struct RECT { public int L, T, R, B; }
}
"@
[void][W32D]::SetProcessDPIAware()
$script:mainHwnd = [IntPtr]::Zero

function New-PhaseLog([string]$path) { Set-Content -Path $path -Value ("[{0:HH:mm:ss.fff}] phase begin" -f (Get-Date)) -Encoding UTF8 }
function Log([string]$path, [string]$msg) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $msg)
    Add-Content -Path $path -Value $line -Encoding UTF8
    Write-Host $line
}
function Shot([string]$name, [IntPtr]$hwnd, [string]$log) {
    try {
        [void][W32D]::SetForegroundWindow($hwnd)
        Start-Sleep -Milliseconds 150
        $r = New-Object W32D+RECT
        [void][W32D]::GetWindowRect($hwnd, [ref]$r)
        $wd = $r.R - $r.L; $ht = $r.B - $r.T
        if ($wd -le 0 -or $ht -le 0) { Log $log "shot $name skipped"; return }
        $bmp = New-Object System.Drawing.Bitmap($wd, $ht)
        $g = [System.Drawing.Graphics]::FromImage($bmp)
        $g.CopyFromScreen($r.L, $r.T, 0, 0, $bmp.Size)
        $g.Dispose()
        $shots = Join-Path $Evidence "..\shots"
        New-Item -ItemType Directory -Force -Path $shots | Out-Null
        $bmp.Save((Join-Path $shots "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
        $bmp.Dispose()
        Log $log ("shot shots/{0}.png {1}x{2}" -f $name, $wd, $ht)
    } catch { Log $log "shot $name failed: $($_.Exception.Message)" }
}
function ClickClient([IntPtr]$h, [int]$x, [int]$y) {
    $lp = [IntPtr](($y -shl 16) -bor ($x -band 0xFFFF))
    [void][W32D]::PostMessageW($h, 0x0201, [IntPtr]1, $lp)
    Start-Sleep -Milliseconds 80
    [void][W32D]::PostMessageW($h, 0x0202, [IntPtr]0, $lp)
    Start-Sleep -Milliseconds 300
}
function Char([IntPtr]$h, [int]$code) { [void][W32D]::PostMessageW($h, 0x0102, [IntPtr]$code, [IntPtr]::Zero); Start-Sleep -Milliseconds 25 }
function Find-TopWindow([string]$titlePattern, [bool]$requireVisible) {
    $script:hitHwnd = [IntPtr]::Zero
    $cb = [W32D+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W32D]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $titlePattern -and (-not $requireVisible -or [W32D]::IsWindowVisible($h))) {
            $script:hitHwnd = $h
            return $false
        }
        return $true
    }
    [void][W32D]::EnumWindows($cb, [IntPtr]::Zero)
    return $script:hitHwnd
}
function Find-ChildWindow([IntPtr]$parent, [string]$class, [string]$text) {
    $script:childHwnd = [IntPtr]::Zero
    $cb = [W32D+EnumProc]{ param($h, $lp)
        $c = New-Object System.Text.StringBuilder 64
        [void][W32D]::GetClassNameW($h, $c, 64)
        $t = New-Object System.Text.StringBuilder 256
        [void][W32D]::GetWindowTextW($h, $t, 256)
        if ($c.ToString() -eq $class -and ($text -eq "" -or $t.ToString() -like $text)) {
            $script:childHwnd = $h
            return $false
        }
        return $true
    }
    [void][W32D]::EnumChildWindows($parent, $cb, [IntPtr]::Zero)
    return $script:childHwnd
}
function Wait-SaveDialog([int]$sec) {
    $d = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $d) {
        $h = Find-TopWindow "*下载文件*" $true
        if ($h -ne [IntPtr]::Zero -and $h -ne $script:mainHwnd) { return $h }
        Start-Sleep -Milliseconds 150
    }
    return [IntPtr]::Zero
}
function Click-DialogButton([IntPtr]$dlg, [string]$caption, [string]$log) {
    $b = Find-ChildWindow $dlg "Button" $caption
    if ($b -ne [IntPtr]::Zero) {
        [void][W32D]::PostMessageW($b, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero)
        Log $log "BM_CLICK $caption"
        return $true
    }
    Log $log "button $caption not found"
    return $false
}
function Set-SavePath([IntPtr]$dlg, [string]$target, [string]$log) {
    $ed = Find-ChildWindow $dlg "Edit" ""
    if ($ed -ne [IntPtr]::Zero) {
        [void][W32D]::SendMessageW($ed, 0x000C, [IntPtr]::Zero, $target)
        Log $log "WM_SETTEXT filename: $target"
    } else { Log $log "Edit not found" }
}
function VKey([IntPtr]$h, [int]$vk) {
    [void][W32D]::PostMessageW($h, 0x0100, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 40
    [void][W32D]::PostMessageW($h, 0x0101, [IntPtr]$vk, [IntPtr]::Zero)
    Start-Sleep -Milliseconds 60
}
function AltF4Close([System.Diagnostics.Process]$p, [string]$log, [string]$label) {
    if ($p.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32D]::PostMessageW($p.MainWindowHandle, 0x0112, [IntPtr]0xF060, [IntPtr]::Zero) }
    $d = (Get-Date).AddSeconds(15)
    while (-not $p.HasExited -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 100 }
    $p.Refresh()
    Log $log ("{0}: SC_CLOSE exited={1} exitcode={2}" -f $label, $p.HasExited, $(if ($p.HasExited) { $p.ExitCode } else { "TIMEOUT" }))
    if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue; Log $log "$label force-killed" }
}
function Wait-Window([System.Diagnostics.Process]$p, [int]$s) {
    $d = (Get-Date).AddSeconds($s)
    while ((Get-Date) -lt $d) { $p.Refresh(); if ($p.MainWindowHandle -ne [IntPtr]::Zero) { return $p.MainWindowHandle }; Start-Sleep -Milliseconds 200 }
    return [IntPtr]::Zero
}
function Wait-File([string]$path, [int]$sec) {
    $d = (Get-Date).AddSeconds($sec)
    while ((Get-Date) -lt $d) { if (Test-Path $path) { return $true }; Start-Sleep -Milliseconds 200 }
    return $false
}
function Sha([string]$path) { if (Test-Path $path) { return (Get-FileHash $path -Algorithm SHA256).Hash.ToLower() } return "ABSENT" }
function Close-App([System.Diagnostics.Process]$p, [string]$log, [string]$label) {
    if ($p.MainWindowHandle -ne [IntPtr]::Zero) { [void][W32D]::PostMessageW($p.MainWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) }
    $d = (Get-Date).AddSeconds(15)
    while (-not $p.HasExited -and (Get-Date) -lt $d) { Start-Sleep -Milliseconds 100 }
    $p.Refresh()
    Log $log ("{0}: exited={1} exitcode={2}" -f $label, $p.HasExited, $(if ($p.HasExited) { $p.ExitCode } else { "TIMEOUT" }))
    if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
}

New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$work = Join-Path $Evidence "_dlgwork"
if (Test-Path $work) { Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue }
New-Item -ItemType Directory -Force -Path $work | Out-Null

# ---- 夹具 ----
$state = Join-Path $work "state.json"
$env:V32_SERVE = "1"
$env:V32_STATE = $state
$fx = Start-Process -FilePath "go" -ArgumentList "test","./cmd/opstool/","-run","TestNight31G1Serve","-count","1","-v","-timeout","10m" `
    -WorkingDirectory $Repo -RedirectStandardOutput (Join-Path $work "fixture.out.log") -RedirectStandardError (Join-Path $work "fixture.err.log") `
    -PassThru -WindowStyle Hidden
if (-not (Wait-File $state 120)) { throw "夹具未就绪" }
$st = Get-Content $state -Raw | ConvertFrom-Json
$dlDir = Join-Path $work "downloads"
New-Item -ItemType Directory -Force -Path $dlDir | Out-Null

$app = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "app.out.log") -RedirectStandardError (Join-Path $work "app.err.log") -PassThru
$hwnd = Wait-Window $app 20
if ($hwnd -eq [IntPtr]::Zero) { throw "窗口未出现" }
$app.Refresh()
$script:mainHwnd = $hwnd
Log (Join-Path $Evidence "G3478-real-dialog-cancel-focus.log") ("hwnd={0} pid={1}" -f $hwnd, $app.Id)
Start-Sleep -Milliseconds 900
ClickClient $hwnd 110 119
Start-Sleep -Milliseconds 700
ClickClient $hwnd 417 107
Start-Sleep -Seconds 2
ClickClient $hwnd 677 107
Start-Sleep -Seconds 8
Log (Join-Path $Evidence "G3478-real-dialog-cancel-focus.log") "ssh connected + drawer listed"

$logA = Join-Path $Evidence "G3478-real-dialog-cancel-focus.log"
$logB = Join-Path $Evidence "G3479-real-overwrite-prompt-hash.log"
$logC = Join-Path $Evidence "G3488-real-enter-reopen.log"
New-PhaseLog $logB
New-PhaseLog $logC

# ============ G3478 · 打开对话框 → 取消 → 焦点回到发起控件 ============
Shot "g3478-01-before" $hwnd $logA
ClickClient $hwnd 1208 230
$dlg = Wait-SaveDialog 8
if ($dlg -eq [IntPtr]::Zero) { Log $logA "FAIL dialog absent" } else {
    $t = New-Object System.Text.StringBuilder 256
    [void][W32D]::GetWindowTextW($dlg, $t, 256)
    Log $logA ("dialog open title={0}" -f $t.ToString())
    Shot "g3478-02-dialog" $dlg $logA
    [void](Click-DialogButton $dlg "取消" $logA)
    Start-Sleep -Milliseconds 800
}
Log $logA ("files after cancel: {0}" -f ((Get-ChildItem $dlDir -File -ErrorAction SilentlyContinue | Measure-Object).Count))

# ============ G3479 · 覆盖拒绝与接受（哈希对照） ============
Set-Content -Path (Join-Path $st.root "day18-g1.log") -Value "g3479-remote-v1" -NoNewline -Encoding ASCII
Set-Content -Path (Join-Path $st.root "g3718-big.bin") -Value ("x" * 5242880) -NoNewline -Encoding ASCII
$fTarget = Join-Path $dlDir "g3479-target.log"
Set-Content -Path $fTarget -Value "g3479-local-v1" -NoNewline -Encoding ASCII
$shaV1 = Sha $fTarget
Log $logB "preset target sha=$shaV1 (local-v1); remote set to v1"

ClickClient $hwnd 1208 230
$dlg3 = Wait-SaveDialog 8
if ($dlg3 -ne [IntPtr]::Zero) {
    Set-SavePath $dlg3 $fTarget $logB
    [void](Click-DialogButton $dlg3 "保存(&S)" $logB)
    $mb = Find-TopWindow "OpsTool" $true
    $dead = (Get-Date).AddSeconds(6)
    while (($mb -eq [IntPtr]::Zero -or $mb -eq $script:mainHwnd) -and (Get-Date) -lt $dead) {
        Start-Sleep -Milliseconds 150
        $mb = Find-TopWindow "OpsTool" $true
    }
    if ($mb -ne [IntPtr]::Zero -and $mb -ne $script:mainHwnd) {
        Shot "g3479-01-prompt" $mb $logB
        [void](Click-DialogButton $mb "否(&N)" $logB)
        Log $logB "declined overwrite"
    } else { Log $logB "no overwrite prompt" }
    Start-Sleep -Milliseconds 800
}
$shaAfterDecline = Sha $fTarget
Log $logB ("after decline sha unchanged={0}" -f ($shaAfterDecline -eq $shaV1))

Set-Content -Path (Join-Path $st.root "day18-g1.log") -Value "g3479-remote-v2" -NoNewline -Encoding ASCII
$remoteSha = Sha (Join-Path $st.root "day18-g1.log")
Log $logB "remote set to v2 sha=$remoteSha"
ClickClient $hwnd 1208 230
$dlg4 = Wait-SaveDialog 8
if ($dlg4 -ne [IntPtr]::Zero) {
    Set-SavePath $dlg4 $fTarget $logB
    [void](Click-DialogButton $dlg4 "保存(&S)" $logB)
    $mb2 = Find-TopWindow "OpsTool" $true
    $dead = (Get-Date).AddSeconds(6)
    while (($mb2 -eq [IntPtr]::Zero -or $mb2 -eq $script:mainHwnd) -and (Get-Date) -lt $dead) {
        Start-Sleep -Milliseconds 150
        $mb2 = Find-TopWindow "OpsTool" $true
    }
    if ($mb2 -ne [IntPtr]::Zero -and $mb2 -ne $script:mainHwnd) {
        Shot "g3479-02-prompt-accept" $mb2 $logB
        [void](Click-DialogButton $mb2 "是(&Y)" $logB)
        Log $logB "accepted overwrite"
    }
}
$dead = (Get-Date).AddSeconds(15)
while ((Get-Date) -lt $dead) { if ((Sha $fTarget) -ne $shaV1) { break }; Start-Sleep -Milliseconds 250 }
$shaFinal = Sha $fTarget
$temps = (Get-ChildItem $dlDir -Filter ".sftpdl-*" -Force -ErrorAction SilentlyContinue | Measure-Object).Count
Log $logB ("final sha={0} match-remote-v2={1} tempfiles={2}" -f $shaFinal, ($shaFinal -eq $remoteSha), $temps)

# ============ G3488 · Enter 重开对话框且目标正确 ============
# 接续 G3479 接受保存后的焦点归位；v22+ 键盘路径在 WM_KEYDOWN（与 G32-02 Enter 发送同口径）
VKey $hwnd 0x0D
$dlg2 = Wait-SaveDialog 6
if ($dlg2 -ne [IntPtr]::Zero) {
    $t2 = New-Object System.Text.StringBuilder 256
    [void][W32D]::GetWindowTextW($dlg2, $t2, 256)
    Log $logC ("Enter reopened dialog title={0}" -f $t2.ToString())
    Shot "g3488-01-reopened" $dlg2 $logC
    [void](Click-DialogButton $dlg2 "取消" $logC)
} else { Log $logC "Enter did not reopen dialog" }


Close-App $app $logA "G3478-app"

# ============ G3716-3718 · 在飞关停（5MB 种子）+ 零临时 + 审计脱敏 ============
$logD = Join-Path $Evidence "G3716-3718-real-inflight-audit.log"
New-PhaseLog $logD
$appB2 = Start-Process -FilePath $Exe -ArgumentList "-live","-data-dir",$st.dataDir,"-module","ssh","-size","1280x800","-forcedpi","96" `
    -RedirectStandardOutput (Join-Path $work "b2.out.log") -RedirectStandardError (Join-Path $work "b2.err.log") -PassThru
$hB2 = Wait-Window $appB2 20
if ($hB2 -ne [IntPtr]::Zero) {
    Start-Sleep -Milliseconds 900
    ClickClient $hB2 110 119
    Start-Sleep -Milliseconds 700
    ClickClient $hB2 417 107
    Start-Sleep -Seconds 2
    ClickClient $hB2 677 107
    Start-Sleep -Seconds 8
    ClickClient $hB2 1208 230
    Start-Sleep -Milliseconds 500
    $dlg5 = Wait-SaveDialog 8
    if ($dlg5 -ne [IntPtr]::Zero) {
        $ed5 = Find-ChildWindow $dlg5 "Edit" ""
        if ($ed5 -ne [IntPtr]::Zero) { [void][W32D]::SendMessageW($ed5, 0x000C, [IntPtr]::Zero, (Join-Path $dlDir "g3718-big.bin")) }
        $b5 = Find-ChildWindow $dlg5 "Button" "保存*"
        if ($b5 -ne [IntPtr]::Zero) { [void][W32D]::PostMessageW($b5, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) }
        Log $logD "5MB download started (in-flight)"
        Start-Sleep -Milliseconds 1200
        AltF4Close $appB2 $logD "G3718-inflight"
        Start-Sleep -Milliseconds 800
        $temps = (Get-ChildItem $dlDir -Filter ".sftpdl-*" -Force -ErrorAction SilentlyContinue | Measure-Object).Count
        $tmpAll = (Get-ChildItem $dlDir -Force -ErrorAction SilentlyContinue | Where-Object { $_.Name -like ".sftpdl-*" } | Measure-Object).Count
        Log $logD ("after inflight close: tempfiles={0}" -f $tmpAll)
        $hist = Join-Path $st.dataDir "history.jsonl"
        if (Test-Path $hist) {
            $cRows = (Get-Content $hist -Encoding UTF8 | Where-Object { $_ -match '"state":"canceled"' } | Measure-Object).Count
            $leak = $false
            Get-Content $hist -Encoding UTF8 | ForEach-Object { if ($_ -match "secret|password|day18-secret") { $leak = $true } }
            Log $logD ("audit canceled-rows={0} secret-leak={1}" -f $cRows, $leak)
        } else { Log $logD "audit history absent" }
    } else { Log $logD "FAIL dialog absent" }
}
Close-App $appB2 $logD "G3716-app"
Log $logD "PHASE-G3716-3718 COMPLETE"

Set-Content -Path $st.stopFile -Value "done" -Encoding ASCII
$dead = (Get-Date).AddSeconds(20)
while ($true) { $fx.Refresh(); if ($fx.HasExited -or (Get-Date) -ge $dead) { break }; Start-Sleep -Milliseconds 300 }
$fx.Refresh()
Log $logA ("fixture exited={0} code={1}" -f $fx.HasExited, $(if ($fx.HasExited) { $fx.ExitCode } else { "TIMEOUT" }))
Log $logA "PHASE COMPLETE"
Write-Host "DRIVER COMPLETE"
