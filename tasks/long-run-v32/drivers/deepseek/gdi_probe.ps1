# gdi_probe.ps1 · v32 D32-04 D3536–D3540：真实进程 GDI/USER 资源采样
#
# 只对本脚本启动的产品进程采样（GetGuiResources），不注入输入、不抢前台。
param(
  [Parameter(Mandatory = $true)][string]$Exe,
  [Parameter(Mandatory = $true)][string]$OutFile,
  [int]$Samples = 6,
  [int]$IntervalMs = 300
)
$ErrorActionPreference = 'Stop'
Add-Type @"
using System;using System.Runtime.InteropServices;
public static class G32 {
  [DllImport("user32.dll")] public static extern uint GetGuiResources(IntPtr h, uint flags);
  [DllImport("kernel32.dll")] public static extern IntPtr OpenProcess(uint access, bool inherit, int pid);
  [DllImport("kernel32.dll")] public static extern bool CloseHandle(IntPtr h);
}
"@

$proc = Start-Process -FilePath $Exe -ArgumentList @('-size', '1200x800', '-bigResult') -PassThru
$lines = New-Object System.Collections.Generic.List[string]
$gdiValues = New-Object System.Collections.Generic.List[int]
$positive = 0
Start-Sleep -Milliseconds 1500
for ($i = 0; $i -le $Samples; $i++) {
  $phase = if ($i -eq 0) { 'idle' } else { "active$i" }
  $h = [G32]::OpenProcess(0x0410, $false, $proc.Id)
  if ($h -eq [IntPtr]::Zero) {
    $lines.Add("$phase pid=$($proc.Id) gdi=unavailable")

  } else {
    $gdi = [int][G32]::GetGuiResources($h, 0)
    $usr = [int][G32]::GetGuiResources($h, 1)
    [void][G32]::CloseHandle($h)
    $gdiValues.Add($gdi)
    if ($gdi -gt 0) { $positive = 1 }
    $lines.Add(("{0} pid={1} gdi={2} user={3}" -f $phase, $proc.Id, $gdi, $usr))
  }
  Start-Sleep -Milliseconds $IntervalMs
}
if (-not $proc.HasExited) { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue }
if ($gdiValues.Count -gt 0) {
  $lo = ($gdiValues | Measure-Object -Minimum).Minimum
  $hi = ($gdiValues | Measure-Object -Maximum).Maximum
  $lines.Add(("SUMMARY samples={0} gdi_min={1} gdi_max={2} delta={3}" -f $gdiValues.Count, $lo, $hi, ($hi - $lo)))
  $lines.Add("POSITIVE_COUNT=$positive")
} else {
  $lines.Add('SUMMARY samples=0 gdi_min=unavailable POSITIVE_COUNT=0')
}
$lines | Out-File -Encoding utf8 $OutFile
$lines | ForEach-Object { Write-Output $_ }

