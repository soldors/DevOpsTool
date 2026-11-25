# d22_common_trigger.ps1 · day-v28 D22 · UIA 双实例共同触发(命名门) + 关闭一个隔离
param([string]$Exe,[string]$Receiver,[int]$Arch = 64)
Add-Type @"
using System;using System.Runtime.InteropServices;using System.Threading;
public static class Ev {
 [DllImport("kernel32.dll",CharSet=CharSet.Unicode,SetLastError=true)] public static extern IntPtr CreateEventW(IntPtr a,bool manual,bool init,string name);
 [DllImport("kernel32.dll",SetLastError=true)] public static extern bool SetEvent(IntPtr h);
 [DllImport("kernel32.dll")] public static extern bool CloseHandle(IntPtr h);
}
"@
$barrier = "D22Gate_" + [guid]::NewGuid().ToString('N')
$h = [Ev]::CreateEventW([IntPtr]::Zero, $true, $false, $barrier)   # manual-reset, not signaled
if ($h -eq [IntPtr]::Zero) { Write-Output "EVENT_CREATE_FAIL"; exit 1 }

$pa = Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720','-uia-experimental') -PassThru
$pb = Start-Process -FilePath $Exe -ArgumentList @('-size','900x680','-uia-experimental') -PassThru
Start-Sleep -Milliseconds 1600
Write-Output "PID_A=$($pa.Id) PID_B=$($pb.Id)"

$la = Join-Path $env:TEMP "d22A.log"; $lb = Join-Path $env:TEMP "d22B.log"
$ra = Start-Process -FilePath $Receiver -ArgumentList @('OpsToolWorkbench',"$($pa.Id)",'--invoke',"--barrier=$barrier") -RedirectStandardOutput $la -PassThru
$rb = Start-Process -FilePath $Receiver -ArgumentList @('OpsToolWorkbench',"$($pb.Id)",'--invoke',"--barrier=$barrier") -RedirectStandardOutput $lb -PassThru

# 等两接收器都进入 BARRIER_WAIT（最多 8s）
$deadline = [DateTime]::UtcNow.AddSeconds(8)
$both = $false
while ([DateTime]::UtcNow -lt $deadline) {
  $a = if (Test-Path $la) { Get-Content $la -Raw } else { "" }
  $b = if (Test-Path $lb) { Get-Content $lb -Raw } else { "" }
  if ($a -match 'BARRIER_WAIT' -and $b -match 'BARRIER_WAIT') { $both = $true; break }
  Start-Sleep -Milliseconds 100
}
Write-Output "BOTH_SUBSCRIBED_AND_WAITING=$both"
[void][Ev]::SetEvent($h)   # 共同放行
$null = $ra.WaitForExit(15000); $null = $rb.WaitForExit(15000)
Write-Output "A_exit=$($ra.ExitCode) B_exit=$($rb.ExitCode)"
# 关闭 A，B 应仍可独立(此处仅证明并发隔离：两日志分别含自身 pid 事件)
Stop-Process -Id $pa.Id -Force -EA SilentlyContinue
$bAlive = -not $pb.HasExited
Write-Output "B_ALIVE_AFTER_A_CLOSE=$bAlive"
Stop-Process -Id $pb.Id -Force -EA SilentlyContinue
[void][Ev]::CloseHandle($h)
Write-Output "=== A LOG ==="; if (Test-Path $la) { Get-Content $la | Select-String 'BARRIER|STRUCT#|INVOKE|COUNTS|SUBSCRIBED' }
Write-Output "=== B LOG ==="; if (Test-Path $lb) { Get-Content $lb | Select-String 'BARRIER|STRUCT#|INVOKE|COUNTS|SUBSCRIBED' }
Write-Output "D22_DONE"
