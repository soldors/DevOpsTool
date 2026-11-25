# uia_occlusion.ps1 · v32 补验 D3525：自有 fixture 部分遮挡产品后 FromPoint 归属
#
# 顺序：产品置顶（TOPMOST）→ fixture 置顶并覆盖产品局部 → 遮挡点应命中 fixture、未遮挡点应命中产品。
# 只操作本次启动的两个自有进程；不注入键鼠、不抢前台。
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
public static class K32 {
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int cx, int cy, uint flags);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint msg, IntPtr w, IntPtr l);
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  public delegate bool EP(IntPtr h, IntPtr l);
  [DllImport("user32.dll")] public static extern bool EnumWindows(EP cb, IntPtr l);
  public struct RECT { public int L, T, R, B; }
  public static IntPtr Find(int pid, string cls) {
    IntPtr f = IntPtr.Zero;
    EnumWindows((h, l) => {
      uint p; GetWindowThreadProcessId(h, out p);
      if (p != (uint)pid) return true;
      if (!IsWindowVisible(h)) return true;
      var sb = new StringBuilder(128); GetClassName(h, sb, 128);
      if (sb.ToString() != cls) return true;
      f = h; return false;
    }, IntPtr.Zero);
    return f;
  }
}
"@
$lines = New-Object System.Collections.Generic.List[string]
$prod = Start-Process -FilePath $Exe -ArgumentList @('-size', '1200x800', '-uia-experimental') -PassThru
$cov = $null
try {
  $pw = [IntPtr]::Zero
  for ($i = 0; $i -lt 60 -and $pw -eq [IntPtr]::Zero; $i++) { Start-Sleep -Milliseconds 200; $pw = [K32]::Find($prod.Id, 'OpsToolWorkbench') }
  if ($pw -eq [IntPtr]::Zero) { $lines.Add('FAIL product window not found'); exit 4 }
  # 产品置顶
  [void][K32]::SetWindowPos($pw, [IntPtr](-1), 0, 0, 0, 0, 0x0001 -bor 0x0002 -bor 0x0040)
  Start-Sleep -Milliseconds 900
  $wr = New-Object K32+RECT; [void][K32]::GetWindowRect($pw, [ref]$wr)
  $lines.Add("product pid=$($prod.Id) hwnd=0x$($pw.ToString('X')) rect=[$($wr.L),$($wr.T),$($wr.R),$($wr.B)]")
  # 未遮挡点：产品右上（模块页签区域之上，但仍在窗内）
  $ux = $wr.R - 120; $uy = $wr.T + 40
  $o1 = & $Receiver --from-point $prod.Id $ux $uy 2>&1
  $o1 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3525-uncovered.log')
  $lines.Add("uncovered($ux,$uy) " + (($o1 | Select-String 'from_point|POINT') | ForEach-Object { $_.Line }) -join ' | ')

  # fixture 置顶并覆盖产品左下区域
  $cov = Start-Process -FilePath $Fixture -ArgumentList @('-size', '640x480', '-uia-experimental') -PassThru -RedirectStandardOutput (Join-Path $OutDir 'D3525-second.log')
  Start-Sleep -Milliseconds 1200
  $cw = [K32]::Find($cov.Id, 'OpsToolWorkbench')
  if ($cw -eq [IntPtr]::Zero) {
    $lines.Add('FAIL fixture window not found')
  } else {
    $cx0 = $wr.L + 60; $cy0 = $wr.B - 260
    [void][K32]::SetWindowPos($cw, [IntPtr](-1), $cx0, $cy0, 320, 220, 0x0040)
    Start-Sleep -Milliseconds 900
    $cr = New-Object K32+RECT; [void][K32]::GetWindowRect($cw, [ref]$cr)
    $lines.Add("fixture pid=$($cov.Id) hwnd=0x$($cw.ToString('X')) visible=$([K32]::IsWindowVisible($cw)) rect=[$($cr.L),$($cr.T),$($cr.R),$($cr.B)]")
    if ($cr.R - $cr.L -lt 100) { $lines.Add('FAIL fixture not positioned') }
    $ox = $cx0 + 60; $oy = $cy0 + 60
    $o2 = & $Receiver --from-point $prod.Id $ox $oy 2>&1
    $o2 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3525-covered.log')
    $lines.Add("covered($ox,$oy) " + (($o2 | Select-String 'from_point|POINT') | ForEach-Object { $_.Line }) -join ' | ')
    # 关闭遮挡后再取同一点
    Stop-Process -Id $cov.Id -Force -ErrorAction SilentlyContinue
    $cov = $null
    Start-Sleep -Milliseconds 800
    $o3 = & $Receiver --from-point $prod.Id $ox $oy 2>&1
    $o3 | Out-File -Encoding utf8 (Join-Path $OutDir 'D3525-uncovered-again.log')
    $lines.Add("covered_point_after_remove($ox,$oy) " + (($o3 | Select-String 'from_point|POINT') | ForEach-Object { $_.Line }) -join ' | ')
  }
}
finally {
  if ($cov -and -not $cov.HasExited) { Stop-Process -Id $cov.Id -Force -ErrorAction SilentlyContinue }
  if (-not $prod.HasExited) {
    [void][K32]::PostMessage($pw, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
    if (-not $prod.WaitForExit(5000)) { Stop-Process -Id $prod.Id -Force }
  }
  $lines | Out-File -Encoding utf8 (Join-Path $OutDir 'D3525-occlusion-run.log')
  $lines | ForEach-Object { Write-Output $_ }
}


