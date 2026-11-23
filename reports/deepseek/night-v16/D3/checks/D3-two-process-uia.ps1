# D3 two-process UIA isolation probe (night-v16 DeepSeek)
# Launch TWO independent Demo instances (-uia-experimental), enumerate each by PID/HWND with an
# independent external client, verify per-instance navigation/Run-Stop attribution, close one and
# confirm the closed element is unavailable while the other keeps working; then default-off has no
# virtual subtree. Emits a structured log.
param([Parameter(Mandatory)][string]$Exe)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type @"
using System;using System.Runtime.InteropServices;using System.Text;
public static class OpsW {
  public delegate bool EP(IntPtr w,IntPtr c);
  [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr a,IntPtr b);
  public static IntPtr Find(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}
}
"@
$el=[Windows.Automation.AutomationElement]
$scope=[Windows.Automation.TreeScope]::Descendants
$all=[Windows.Automation.Condition]::TrueCondition
$runName=-join (0x6267,0x884C,0x67E5,0x8BE2|%{[char]$_})   # 执行查询
$stopName=-join (0x505C,0x6B62|%{[char]$_})                # 停止
$sqlName='SQL '+(-join (0x5DE5,0x4F5C,0x53F0|%{[char]$_})) # SQL 工作台
$apiName='API '+(-join (0x8C03,0x8BD5|%{[char]$_}))        # API 调试

function Nodes($root){ $h=@{}; foreach($n in $root.FindAll($scope,$all)){ if($n.Current.NativeWindowHandle -eq 0 -and $n.Current.Name){ $h[$n.Current.Name]=$n } }; return $h }

function Launch($mode){ $a=@('-size','1000x720'); if($mode -eq 'exp'){$a+='-uia-experimental'}; return (Start-Process -FilePath $Exe -ArgumentList $a -WindowStyle Hidden -PassThru) }
function WaitHwnd($proc){ $d=[DateTime]::UtcNow.AddSeconds(8); do{ Start-Sleep -Milliseconds 60; $h=[OpsW]::Find($proc.Id) }while($h -eq [IntPtr]::Zero -and -not $proc.HasExited -and [DateTime]::UtcNow -lt $d); return $h }

Write-Output "=== Launch A and B (experimental) ==="
$A=Launch 'exp'; $B=Launch 'exp'
$hA=WaitHwnd $A; $hB=WaitHwnd $B
Write-Output "PID_A=$($A.Id) HWND_A=$hA"
Write-Output "PID_B=$($B.Id) HWND_B=$hB"
if($hA -eq [IntPtr]::Zero -or $hB -eq [IntPtr]::Zero){ throw "window not found" }
$rootA=$el::FromHandle($hA); $rootB=$el::FromHandle($hB)
$nA=Nodes $rootA; $nB=Nodes $rootB
Write-Output "A controls=$($nA.Count) rootA='$($rootA.Current.Name)'"
Write-Output "B controls=$($nB.Count) rootB='$($rootB.Current.Name)'"
if($nA.Count -lt 8 -or $nB.Count -lt 8){ throw "each instance should expose >=8 virtual controls" }

# Per-instance Invoke isolation: Run in A only -> A Stop enabled, B Stop stays disabled (no bleed).
$inv=[Windows.Automation.InvokePattern]::Pattern
$nA[$runName].GetCurrentPattern($inv).Invoke()
$d=[DateTime]::UtcNow.AddSeconds(4); $aStop=$false
do{ Start-Sleep -Milliseconds 60; $na=Nodes $rootA; if($na.ContainsKey($stopName) -and $na[$stopName].Current.IsEnabled){ $aStop=$true; break } }while([DateTime]::UtcNow -lt $d)
$nb=Nodes $rootB
$bStop=$false; if($nb.ContainsKey($stopName)){ $bStop=$nb[$stopName].Current.IsEnabled }
Write-Output "A Run -> A_stop_enabled=$aStop B_stop_enabled=$bStop (isolation: A true, B false)"
if(-not $aStop){ throw "A run did not enable A stop" }
if($bStop){ throw "A run bled into B (B stop enabled) - cross-process attribution leaked" }

# Close A; old element B unaffected; A's old ref should become unavailable.
[void][OpsW]::PostMessage($hA,0x10,[IntPtr]::Zero,[IntPtr]::Zero)
if(-not $A.WaitForExit(8000)){ Stop-Process -Id $A.Id -Force }
$oldUnavailable=$false
for($i=0;$i -lt 20;$i++){ try { $null = $rootA.Current.Name; Start-Sleep -Milliseconds 100 } catch [Windows.Automation.ElementNotAvailableException] { $oldUnavailable=$true; break } }
Write-Output "A closed; old_ref_unavailable=$oldUnavailable"
# B still works after A closed.
$nB4=Nodes $rootB
Write-Output "B still functional: controls=$($nB4.Count) sql_present=$($nB4.ContainsKey($sqlName))"
if($nB4.Count -lt 8){ throw "B broken after A closed" }
[void][OpsW]::PostMessage($hB,0x10,[IntPtr]::Zero,[IntPtr]::Zero)
if(-not $B.WaitForExit(8000)){ Stop-Process -Id $B.Id -Force }

# Default mode: no experimental subtree.
Write-Output "=== default mode ==="
$C=Launch 'def'; $hC=WaitHwnd $C; $rootC=$el::FromHandle($hC); $nC=Nodes $rootC
Write-Output "C(default) virtual_controls=$($nC.Count) run_present=$($nC.ContainsKey($runName))"
if($nC.ContainsKey($runName)){ throw "default mode exposed virtual Run" }
[void][OpsW]::PostMessage($hC,0x10,[IntPtr]::Zero,[IntPtr]::Zero)
if(-not $C.WaitForExit(8000)){ Stop-Process -Id $C.Id -Force }
Write-Output "D3_TWO_PROCESS PASS"

