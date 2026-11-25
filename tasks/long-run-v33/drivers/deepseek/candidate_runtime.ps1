# candidate_runtime.ps1 · v32 D32-05 D3556–D3560：候选运行时检查（本机）
#
# 对每个候选：启动 → 等窗口出现 → 记录 类名/PID/HWND/窗口矩形/客户区/系统DPI → 关闭。
# 只操本次启动进程；不注入键鼠、不抢前台。
param(
  [Parameter(Mandatory = $true)][string]$ExeList,
  [Parameter(Mandatory = $true)][string]$OutFile
)
$ErrorActionPreference = 'Stop'
Add-Type @"
using System;using System.Text;using System.Runtime.InteropServices;
public static class C32 {
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint msg, IntPtr w, IntPtr l);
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
$dpi = (Get-ItemProperty 'HKCU:\Control Panel\Desktop\WindowMetrics' -Name AppliedDPI -ErrorAction SilentlyContinue).AppliedDPI
$lines = New-Object System.Collections.Generic.List[string]
$lines.Add(("host appliedDPI={0} scale={1}%" -f $dpi, [int]($dpi / 96 * 100)))
foreach ($path in ($ExeList -split ',' | ForEach-Object { $_.Trim() } | Where-Object { $_ })) {
  $name = [IO.Path]::GetFileName($path)
  $proc = Start-Process -FilePath $path -ArgumentList @('-size', '1200x800') -PassThru
  $hwnd = [IntPtr]::Zero
  for ($i = 0; $i -lt 50 -and $hwnd -eq [IntPtr]::Zero; $i++) {
    Start-Sleep -Milliseconds 200
    $hwnd = [C32]::Find($proc.Id, 'OpsToolWorkbench')
  }
  if ($hwnd -eq [IntPtr]::Zero) {
    $lines.Add(("$name FAIL window-not-found pid={0} exited={1}" -f $proc.Id, $proc.HasExited))
  } else {
    $wr = New-Object C32+RECT; [void][C32]::GetWindowRect($hwnd, [ref]$wr)
    $cr = New-Object C32+RECT; [void][C32]::GetClientRect($hwnd, [ref]$cr)
    $lines.Add(("{0} OK pid={1} hwnd=0x{2:X} window=[{3},{4},{5},{6}] client={7}x{8}" -f `
          $name, $proc.Id, $hwnd.ToInt64(), $wr.L, $wr.T, $wr.R, $wr.B, ($cr.R - $cr.L), ($cr.B - $cr.T)))
    [void][C32]::PostMessage($hwnd, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
  }
  if (-not $proc.WaitForExit(6000)) { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue }
}
$lines | Out-File -Encoding utf8 $OutFile
$lines | ForEach-Object { Write-Output $_ }

