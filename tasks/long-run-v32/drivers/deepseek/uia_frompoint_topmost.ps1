# uia_frompoint_topmost.ps1 · v32 补验 D3522/D3523/D3525：置顶后 FromPoint / 最小化 / 遮挡
#
# 只操作本次启动的产品进程与自有 fixture 窗口；不注入键鼠。
# 通过 SetWindowPos(HWND_TOPMOST) 把自有窗口提到 z 序最前，避免被控制台窗口遮挡。
param(
  [Parameter(Mandatory = $true)][string]$Exe,
  [Parameter(Mandatory = $true)][string]$Receiver,
  [Parameter(Mandatory = $true)][string]$Fixture,
  [Parameter(Mandatory = $true)][string]$OutDir
)
$ErrorActionPreference = 'Stop'
if (-not (Test-Path $OutDir)) { New-Item -ItemType Directory -Path $OutDir -Force | Out-Null }
Add-Type @"
using System;using System.Text;using System.Runtime.InteropServices;
public static class F32 {
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int cmd);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint msg, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  public delegate bool EP(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] public static extern bool EnumWindows(EP cb, IntPtr l);
  public struct RECT { public int L, T, R, B; }
  public static IntPtr Find(int pid, string cls) {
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
$proc = Start-Process -FilePath $Exe -ArgumentList @('-size', '1200x800', '-uia-experimental') -PassThru
$cov = $null
try {
  $hwnd = [IntPtr]::Zero
  for ($i = 0; $i -lt 60 -and $hwnd -eq [IntPtr]::Zero; $i++) { Start-Sleep -Milliseconds 200; $hwnd = [F32]::Find($proc.Id, 'OpsToolWorkbench') }
  if ($hwnd -eq [IntPtr]::Zero) { $lines.Add("FAIL product window not found"); $lines | Out-File -Encoding utf8 (Join-Path $OutDir 'D3522-topmost.log'); exit 4 }
  $wr = New-Object F32+RECT; [void][F32]::GetWindowRect($hwnd, [ref]$wr)
  # 置顶（不抢前台，仅提 z 序）
  [void][F32]::SetWindowPos($hwnd, [IntPtr](-1), 0, 0, 0, 0, 0x0001 -bor 0x0002 -bor 0x0040)
  Start-Sleep -Milliseconds 700
  $dump = & $Receiver --dump-tree $proc.Id 2>&1
  $dump | Out-File -Encoding utf8 (Join-Path $OutDir 'D3522-topmost-dump.log')
  $root = ($dump | Select-String '^ROOT' | Select-Object -First 1).Line
  $lines.Add("D3522 window=[$($wr.L),$($wr.T),$($wr.R),$($wr.B)] root=$root")
  # 取一个子节点（模块页签）中心作为取样点
  $child = ($dump | Select-String '^CHILD' | Where-Object { $_ -match 'SQL 工作台' } | Select-Object -First 1)
  if (-not $child) { $child = ($dump | Select-String '^CHILD' | Select-Object -First 1) }
  if ($child -match 'bounds=\[(-?\d+),(-?\d+),(-?\d+),(-?\d+)\]') {
    $cx = [int](([int]$Matches[1] + [int]$Matches[3]) / 2); $cy = [int](([int]$Matches[2] + [int]$Matches[4]) / 2)
    $fp1 = & $Receiver --from-point $proc.Id $cx $cy 2>&1
    $fp1 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3522-frompoint-topmost.log')
    $lines.Add("D3522 sample=($cx,$cy) " + (($fp1 | Select-String 'from_point|POINT' | ForEach-Object { $_.Line }) -join ' | '))
    # 移动窗口后，新位置再取点
    [void][F32]::SetWindowPos($hwnd, [IntPtr](-1), $wr.L + 160, $wr.T + 90, 0, 0, 0x0001 -bor 0x0004 -bor 0x0040)
    Start-Sleep -Milliseconds 700
    $wr2 = New-Object F32+RECT; [void][F32]::GetWindowRect($hwnd, [ref]$wr2)
    $dump2 = & $Receiver --dump-tree $proc.Id 2>&1
    $dump2 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3522-topmost-dump-moved.log')
    $child2 = ($dump2 | Select-String '^CHILD' | Where-Object { $_ -match 'SQL 工作台' } | Select-Object -First 1)
    if ($child2 -match 'bounds=\[(-?\d+),(-?\d+),(-?\d+),(-?\d+)\]') {
      $mx = [int](([int]$Matches[1] + [int]$Matches[3]) / 2); $my = [int](([int]$Matches[2] + [int]$Matches[4]) / 2)
      $fp2 = & $Receiver --from-point $proc.Id $mx $my 2>&1
      $fp2 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3522-frompoint-moved.log')
      $lines.Add("D3522 moved=[$($wr2.L),$($wr2.T),$($wr2.R),$($wr2.B)] sample=($mx,$my) " + (($fp2 | Select-String 'from_point|POINT' | ForEach-Object { $_.Line }) -join ' | '))
    }
    # 最小化后取原来那个点：不应命中产品
    [void][F32]::ShowWindow($hwnd, 6)
    Start-Sleep -Milliseconds 800
    $fp3 = & $Receiver --from-point $proc.Id $mx $my 2>&1
    $fp3 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3523-frompoint-minimized.log')
    $lines.Add("D3523 minimized " + (($fp3 | Select-String 'from_point|POINT|FAIL' | ForEach-Object { $_.Line }) -join ' | '))
    # 恢复
    [void][F32]::ShowWindow($hwnd, 9); [void][F32]::SetWindowPos($hwnd, [IntPtr](-1), 0, 0, 0, 0, 0x0001 -bor 0x0002 -bor 0x0040)
    Start-Sleep -Milliseconds 800
    # 遮挡：自有 fixture 置顶覆盖取样点
    $cov = Start-Process -FilePath $Fixture -PassThru -RedirectStandardOutput (Join-Path $OutDir 'D3525-fixture.log')
    Start-Sleep -Milliseconds 1000
    $covH = [F32]::Find($cov.Id, 'OpsToolDay22UiaFixture')
    if ($covH -ne [IntPtr]::Zero) {
      [void][F32]::SetWindowPos($covH, [IntPtr](-1), $mx - 80, $my - 50, 260, 180, 0x0004 -bor 0x0040)
      Start-Sleep -Milliseconds 700
    }
    $fp4 = & $Receiver --from-point $proc.Id $mx $my 2>&1
    $fp4 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3525-frompoint-occluded.log')
    $lines.Add("D3525 occluded cov_pid=$($cov.Id) " + (($fp4 | Select-String 'from_point|POINT|FAIL' | ForEach-Object { $_.Line }) -join ' | '))
    if ($cov -and -not $cov.HasExited) { Stop-Process -Id $cov.Id -Force }
    $cov = $null
    Start-Sleep -Milliseconds 500
    $fp5 = & $Receiver --from-point $proc.Id $mx $my 2>&1
    $fp5 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3525-frompoint-uncovered.log')
    $lines.Add("D3525 uncovered " + (($fp5 | Select-String 'from_point|POINT|FAIL' | ForEach-Object { $_.Line }) -join ' | '))
  } else {
    $lines.Add("FAIL no child bounds parsed")
  }
}
finally {
  if ($cov -and -not $cov.HasExited) { Stop-Process -Id $cov.Id -Force -ErrorAction SilentlyContinue }
  if (-not $proc.HasExited) {
    [void][F32]::PostMessage($hwnd, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
    if (-not $proc.WaitForExit(5000)) { Stop-Process -Id $proc.Id -Force }
  }
  $lines | Out-File -Encoding utf8 (Join-Path $OutDir 'D3522-topmost.log')
  $lines | ForEach-Object { Write-Output $_ }
}
