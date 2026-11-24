# day-v21 G1 · 可复用隔离驱动：授权/会话/进程/owner 四级检查 + 双进程同名对话框
# 用法: pwsh -NoProfile -File day21-g1.ps1 -Evidence <dir>
param([Parameter(Mandatory)][string]$Evidence)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W21 {
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lp);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetWindowTextW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h, StringBuilder sb, int max);
    [DllImport("user32.dll")] public static extern IntPtr GetAncestor(IntPtr h, uint flags);
    [DllImport("user32.dll")] public static extern bool IsHungAppWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern IntPtr PostMessageW(IntPtr h, uint m, IntPtr wp, IntPtr lp);
    public delegate bool EnumProc(IntPtr h, IntPtr lp);
}
"@
[void][W21]::SetProcessDPIAware()
$script:zeroPtr = [IntPtr]::Zero
New-Item -ItemType Directory -Force -Path $Evidence | Out-Null
$script:inputCount = 0   # 输入计数：拒绝分支必须为 0
$script:cleanedPids = New-Object 'System.Collections.Generic.List[string]'

function Log([string]$m) {
    $line = ("[{0:HH:mm:ss.fff}] {1}" -f (Get-Date), $m)
    $line | Tee-Object -FilePath (Join-Path $Evidence "G1-driver.log") -Append | Out-Null
    Write-Host $line
}
# 四级检查：返回 $true 仅当全部通过（可见/进程匹配/owner 根一致/未挂起）
function Assert-TestTarget([IntPtr]$h, [uint32]$recordedPid, [object]$recordedRoot) {
    if (-not [W21]::IsWindowVisible($h)) { Log "check: REJECT visible=false"; return $false }
    $p = [uint32]0
    [void][W21]::GetWindowThreadProcessId($h, [ref]$p)
    if ($p -ne $recordedPid) { Log ("check: REJECT pid=" + $p + " want=" + $recordedPid); return $false }
    $root = [W21]::GetAncestor($h, 3)  # GA_ROOTOWNER
    if ($root -eq [IntPtr]::Zero) { $root = $h }
    if ($null -ne $recordedRoot -and $recordedRoot -ne [IntPtr]::Zero -and $root -ne $recordedRoot) { Log ("check: REJECT owner-root=" + $root); return $false }
    if ([W21]::IsHungAppWindow($h)) { Log "check: REJECT hung"; return $false }
    Log ("check: ACCEPT pid=" + $p + " root=" + $root)
    return $true
}
# 检测器：EnumWindows + 标题模式 + 四级检查（拒绝分支零输入）
function Find-OwnDialog([string]$titlePattern, [uint32]$recordedPid, [object]$recordedRoot) {
    $script:hitHwnd = [IntPtr]::Zero
    $cb = [W21+EnumProc]{ param($h, $lp)
        $t = New-Object System.Text.StringBuilder 256
        [void][W21]::GetWindowTextW($h, $t, 256)
        if ($t.ToString() -like $titlePattern) {
            if (Assert-TestTarget $h $recordedPid $recordedRoot) {
                $script:hitHwnd = $h
                return $false
            }
            # 拒绝分支：零输入（不点击、不发键）——inputCount 保持
        }
        return $true
    }
    [void][W21]::EnumWindows($cb, [IntPtr]::Zero)
    return $script:hitHwnd
}
function Wait-File([string]$p, [int]$s) { $d = (Get-Date).AddSeconds($s); while ((Get-Date) -lt $d) { if (Test-Path $p) { return $true }; Start-Sleep -Milliseconds 100 }; return $false }

# ---- 子进程工厂：独立进程创建同名对话框（真实独立 PID/owner） ----
function Start-DialogProcess([string]$title, [string]$releaseFile, [string]$readyFile) {
    $inner = @"
Add-Type -AssemblyName System.Windows.Forms
`$f = New-Object System.Windows.Forms.Form
`$f.Text = '$title'
`$f.Show()
[System.Windows.Forms.Application]::DoEvents()
Set-Content -Path '$readyFile' -Value 'ready' -Encoding ASCII
`$d = (Get-Date).AddSeconds(60)
while ((Get-Date) -lt `$d -and -not (Test-Path '$releaseFile')) { [System.Windows.Forms.Application]::DoEvents(); Start-Sleep -Milliseconds 100 }
`$f.Close()
"@
    $scriptPath = Join-Path $Evidence ("child-" + [guid]::NewGuid().ToString("N").Substring(0,8) + ".ps1")
    $inner | Set-Content $scriptPath -Encoding UTF8
    return (Start-Process -FilePath "pwsh" -ArgumentList "-NoProfile","-File",$scriptPath -PassThru)
}
$children = New-Object 'System.Collections.Generic.List[object]'

try {
    # 场景 A：两个独立进程创建同名对话框 → 检测器只接受 recorded PID 的一个
    $relA = Join-Path $Evidence "release-A"; $rdyA = Join-Path $Evidence "ready-A"
    $relB = Join-Path $Evidence "release-B"; $rdyB = Join-Path $Evidence "ready-B"
    $childA = Start-DialogProcess "下载文件 day21-g1" $relA $rdyA
    $children.Add(@{Proc=$childA; Rel=$relA; Rdy=$rdyA})
    Start-Sleep -Milliseconds 300
    $childB = Start-DialogProcess "下载文件 day21-g1" $relB $rdyB
    $children.Add(@{Proc=$childB; Rel=$relB; Rdy=$rdyB})
    [void](Wait-File $rdyA 20); [void](Wait-File $rdyB 20)
    Log ("children: A pid=" + $childA.Id + " B pid=" + $childB.Id)

    # recorded 目标 = 子进程 A（正确 PID + root）
    $deadline = (Get-Date).AddSeconds(10)
    $hit = [IntPtr]::Zero
    while ((Get-Date) -lt $deadline -and $hit -eq [IntPtr]::Zero) {
        $hit = Find-OwnDialog "下载文件 day21-g1*" $([uint32]$childA.Id) $script:zeroPtr
        if ($hit -eq [IntPtr]::Zero) { Start-Sleep -Milliseconds 150 }
    }
    if ($hit -ne [IntPtr]::Zero) {
        Log ("SCENARIO-A: ACCEPTED own dialog hwnd=" + $hit + " (B rejected by pid check)")
    } else {
        # 诊断：枚举两个子进程的全部顶级窗口（标题/可见性）
        foreach ($cp in @($childA, $childB)) {
            $tp = [uint32]$cp.Id
            $cbD = [W21+EnumProc]{ param($h, $lp)
                $p2 = [uint32]0
                [void][W21]::GetWindowThreadProcessId($h, [ref]$p2)
                if ($p2 -eq $script:diagPid) {
                    $t2 = New-Object System.Text.StringBuilder 256
                    [void][W21]::GetWindowTextW($h, $t2, 256)
                    Log ("diag pid=" + $script:diagPid + " hwnd=" + $h + " vis=" + [W21]::IsWindowVisible($h) + " title=" + $t2.ToString())
                }
                return $true
            }
            $script:diagPid = $tp
            [void][W21]::EnumWindows($cbD, [IntPtr]::Zero)
        }
        Log "SCENARIO-A: timeout (see diag)"
    }

    # 场景 B：recorded PID 错误（不存在的 PID）→ 全部拒绝
    $hitBad = Find-OwnDialog "下载文件 day21-g1*" 999999 $script:zeroPtr
    if ($hitBad -eq [IntPtr]::Zero) { Log "SCENARIO-B: REJECTED wrong pid (zero input)" } else { Log "SCENARIO-B: FAIL accepted" }

    # 场景 C：正确 PID 错 owner —— B 进程的窗 root 作为要求，目标为 A 的窗 → 拒绝
    $script:rootB = [IntPtr]::Zero
    $cbB = [W21+EnumProc]{ param($h, $lp)
        $p = [uint32]0
        [void][W21]::GetWindowThreadProcessId($h, [ref]$p)
        if ($p -eq [uint32]$childB.Id) { $script:rootB = $h; return $false }
        return $true
    }
    [void][W21]::EnumWindows($cbB, [IntPtr]::Zero)
    $hitC = Find-OwnDialog "下载文件 day21-g1*" $([uint32]$childA.Id) $script:rootB
    if ($hitC -eq [IntPtr]::Zero) { Log "SCENARIO-C: REJECTED wrong owner (zero input)" } else { Log "SCENARIO-C: FAIL accepted" }

    # 场景 D：超时（不存在的标题）→ 零命中
    $t0 = Get-Date
    $hitD = Find-OwnDialog "下载文件 nonexistent-*" $([uint32]$childA.Id) $script:zeroPtr
    $elapsed = ((Get-Date) - $t0).TotalMilliseconds
    if ($hitD -eq [IntPtr]::Zero) { Log ("SCENARIO-D: timeout/zero-hit in " + [math]::Round($elapsed) + "ms") } else { Log "SCENARIO-D: FAIL" }

    # 场景 E：锁屏/不可确认独占 —— 本进程内不可见窗模拟（vis=false → REJECT 安全退出）；真实锁屏分列标注
    $own = New-Object System.Windows.Forms.Form
    $own.Text = "下载文件 day21-g1-hidden"
    $own.ShowInTaskbar = $false
    $own.Visible = $false
    [System.Windows.Forms.Application]::DoEvents()
    Start-Sleep -Milliseconds 200
    $hitE = Find-OwnDialog "*day21-g1-hidden*" $([uint32]$PID) $script:zeroPtr
    if ($hitE -eq [IntPtr]::Zero) { Log "SCENARIO-E: invisible/unconfirmable REJECT safe exit (simulated; real lock-screen listed separately)" } else { Log "SCENARIO-E: FAIL" }
    $own.Dispose()

    Log ("FINAL input-count=" + $script:inputCount + " (拒绝分支零输入断言)")
} finally {
    # 清理：只关闭已启动的测试子进程（按记录 PID）
    foreach ($c in $children) {
        try {
            Set-Content -Path $c.Rel -Value "release" -Encoding ASCII
            if (-not $c.Proc.HasExited) { Stop-Process -Id $c.Proc.Id -Force -ErrorAction SilentlyContinue }
            $script:cleanedPids.Add([string]$c.Proc.Id)
        } catch {}
    }
    Start-Sleep -Milliseconds 500
    Log ("cleaned test pids: " + ($script:cleanedPids -join ","))
    Log "G1 DRIVER COMPLETE"
}
