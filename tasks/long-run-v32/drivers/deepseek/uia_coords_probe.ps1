# uia_coords_probe.ps1 · v32 D32-04 D3521–D3525：外部 UIA 坐标 / FromPoint / 最小化 / 遮挡
#
# 只操作本次启动的产品进程与自有夹具窗口，不注入键鼠、不抢前台。
# 用法：pwsh -NoProfile -File tasks/long-run-v32/drivers/deepseek/uia_coords_probe.ps1 -Exe dist\v32-x64.exe -Receiver dist\drivers\uia_receiver_x64.exe -OutDir <dir>
param(
  [Parameter(Mandatory = $true)][string]$Exe,
  [Parameter(Mandatory = $true)][string]$Receiver,
  [Parameter(Mandatory = $true)][string]$OutDir
)
$ErrorActionPreference = 'Stop'
if (-not (Test-Path $OutDir)) { New-Item -ItemType Directory -Path $OutDir -Force | Out-Null }

Add-Type @"
using System;using System.Text;using System.Runtime.InteropServices;
public static class U32 {
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int cmd);
  [DllImport("user32.dll")] public static extern IntPtr FindWindow(string cls, string title);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint msg, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  public delegate bool EP(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] public static extern bool EnumWindows(EP cb, IntPtr l);
  public struct RECT { public int L, T, R, B; }
  public static IntPtr FindByPidClass(int pid, string cls) {
    IntPtr found = IntPtr.Zero;
    EnumWindows((h, l) => {
      uint p; GetWindowThreadProcessId(h, out p);
      if (p != (uint)pid) return true;
      if (!IsWindowVisible(h)) return true;
      var sb = new StringBuilder(128); GetClassName(h, sb, 128);
      if (sb.ToString() != cls) return true;
      found = h; return false;
    }, IntPtr.Zero);
    return found;
  }
}
"@

$lines = New-Object System.Collections.Generic.List[string]
function Log([string]$text) { $lines.Add($text); Write-Output $text }

$proc = Start-Process -FilePath $Exe -ArgumentList @('-size', '1200x800', '-uia-experimental') -PassThru
try {
  $hwnd = [IntPtr]::Zero
  for ($i = 0; $i -lt 60 -and $hwnd -eq [IntPtr]::Zero; $i++) {
    Start-Sleep -Milliseconds 200
    $hwnd = [U32]::FindByPidClass($proc.Id, 'OpsToolWorkbench')
  }
  if ($hwnd -eq [IntPtr]::Zero) { Log "FAIL window not found pid=$($proc.Id)"; $lines | Out-File -Encoding utf8 (Join-Path $OutDir 'D3521-3525-coords.log'); exit 4 }

  $wr = New-Object U32+RECT; [void][U32]::GetWindowRect($hwnd, [ref]$wr)
  $cr = New-Object U32+RECT; [void][U32]::GetClientRect($hwnd, [ref]$cr)
  Log ("D3521 pid={0} hwnd=0x{1:X} window=[{2},{3},{4},{5}] client={6}x{7}" -f $proc.Id, $hwnd.ToInt64(), $wr.L, $wr.T, $wr.R, $wr.B, ($cr.R - $cr.L), ($cr.B - $cr.T))

  $dump1 = & $Receiver --dump-tree $proc.Id 2>&1
  $dump1 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3521-dump.log')
  $root = ($dump1 | Select-String '^ROOT' | Select-Object -First 1).Line
  Log ("D3521 root=" + $root)

  # 取根中心点做 FromPoint
  if ($root -match 'bounds=\[(-?\d+),(-?\d+),(-?\d+),(-?\d+)\]') {
    $l = [int]$Matches[1]; $t = [int]$Matches[2]; $r2 = [int]$Matches[3]; $b = [int]$Matches[4]
    $cx = [int](($l + $r2) / 2); $cy = [int](($t + $b) / 2)
    Log ("D3521 root_center=({0},{1})" -f $cx, $cy)
    $fp1 = & $Receiver --from-point $proc.Id $cx $cy 2>&1
    $fp1 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3522-frompoint-before-move.log')
    Log ("D3522 before_move " + (($fp1 | Select-String 'from_point|POINT' | ForEach-Object { $_.Line }) -join ' | '))

    # 移动窗口 +200/+120 后就同一屏幕点再取 FromPoint
    [void][U32]::SetWindowPos($hwnd, [IntPtr]::Zero, $wr.L + 200, $wr.T + 120, 0, 0, 0x0001 -bor 0x0004)
    Start-Sleep -Milliseconds 600
    $wr2 = New-Object U32+RECT; [void][U32]::GetWindowRect($hwnd, [ref]$wr2)
    Log ("D3522 moved_window=[{0},{1},{2},{3}]" -f $wr2.L, $wr2.T, $wr2.R, $wr2.B)
    $dump2 = & $Receiver --dump-tree $proc.Id 2>&1
    $dump2 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3522-dump-after-move.log')
    $root2 = ($dump2 | Select-String '^ROOT' | Select-Object -First 1).Line
    Log ("D3522 root_after_move=" + $root2)
    $fp2 = & $Receiver --from-point $proc.Id ([int](($l + $r2) / 2) + 200) ([int](($t + $b) / 2) + 120) 2>&1
    $fp2 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3522-frompoint-after-move.log')
    Log ("D3522 after_move " + (($fp2 | Select-String 'from_point|POINT' | ForEach-Object { $_.Line }) -join ' | '))

    # 最小化 → FromPoint
    [void][U32]::ShowWindow($hwnd, 6)
    Start-Sleep -Milliseconds 700
    $fp3 = & $Receiver --from-point $proc.Id $cx $cy 2>&1
    $fp3 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3523-frompoint-minimized.log')
    Log ("D3523 minimized " + (($fp3 | Select-String 'from_point|POINT|FAIL' | ForEach-Object { $_.Line }) -join ' | '))

    # 恢复 → 重新枚举 → 与新坐标 FromPoint
    [void][U32]::ShowWindow($hwnd, 9)
    Start-Sleep -Milliseconds 700
    $wr3 = New-Object U32+RECT; [void][U32]::GetWindowRect($hwnd, [ref]$wr3)
    $dump3 = & $Receiver --dump-tree $proc.Id 2>&1
    $dump3 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3524-dump-after-restore.log')
    $root3 = ($dump3 | Select-String '^ROOT' | Select-Object -First 1).Line
    Log ("D3524 restored_window=[{0},{1},{2},{3}] root={4}" -f $wr3.L, $wr3.T, $wr3.R, $wr3.B, $root3)

    # 遮挡：用自有 fixture 窗口覆盖根中心点
    $fixture = Join-Path (Split-Path $Receiver -Parent) 'uia_fixture_x64.exe'
    if (Test-Path $fixture) {
      $cov = Start-Process -FilePath $fixture -PassThru -RedirectStandardOutput (Join-Path $OutDir 'D3525-fixture.log')
      Start-Sleep -Milliseconds 900
      $covHwnd = [U32]::FindByPidClass($cov.Id, 'OpsToolDay22UiaFixture')
      if ($covHwnd -ne [IntPtr]::Zero) {
        [void][U32]::SetWindowPos($covHwnd, [IntPtr](-1), [int](($wr3.L + $wr3.R) / 2) - 60, [int](($wr3.T + $wr3.B) / 2) - 40, 240, 160, 0x0004)
        Start-Sleep -Milliseconds 500
      }
      $fp4 = & $Receiver --from-point $proc.Id ([int](($wr3.L + $wr3.R) / 2)) ([int](($wr3.T + $wr3.B) / 2)) 2>&1
      $fp4 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3525-frompoint-occluded.log')
      Log ("D3525 occluded " + (($fp4 | Select-String 'from_point|POINT|FAIL' | ForEach-Object { $_.Line }) -join ' | '))
      if (-not $cov.HasExited) { Stop-Process -Id $cov.Id -Force }
    }
  }
}
finally {
  if (-not $proc.HasExited) {
    [void][U32]::PostMessage($hwnd, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
    if (-not $proc.WaitForExit(5000)) { Stop-Process -Id $proc.Id -Force }
  }
  $lines | Out-File -Encoding utf8 (Join-Path $OutDir 'D3521-3525-coords.log')
}
