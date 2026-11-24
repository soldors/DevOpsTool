# D2 OpsTool UIA delivery probe (day-v21 DeepSeek)
# External STA client subscribes to OpsTool (experimental), triggers navigation Invoke and Run, records
# per-type received events + Invoke return. Distinguishes Raise/S_OK (call layer) from client receipt.
param([Parameter(Mandatory)][string]$Exe,[string]$Arch="x64")
$ErrorActionPreference='Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, System.Windows.Forms
Add-Type @"
using System;using System.Runtime.InteropServices;using System.Text;
public static class U{
 public delegate bool EP(IntPtr w,IntPtr c);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
 [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr a,IntPtr b);
 public static IntPtr FindTop(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}}
"@
$AE=[Windows.Automation.AutomationElement]; $Tree=[Windows.Automation.TreeScope]
$p=Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720','-uia-experimental') -PassThru
$h=[IntPtr]::Zero; $lim=[DateTime]::UtcNow.AddSeconds(8)
do{ Start-Sleep -Milliseconds 100; $h=[U]::FindTop($p.Id) }while($h -eq [IntPtr]::Zero -and [DateTime]::UtcNow -lt $lim)
if($h -eq [IntPtr]::Zero){ Write-Output "FAIL no-window pid=$($p.Id)"; try{Stop-Process -Id $p.Id -Force}catch{}; exit 2 }
$root=$AE::FromHandle($h)
$global:propE=0;$global:structE=0;$global:focusE=0;$global:names=@();$global:stypes=@()
$hP=[System.Windows.Automation.AutomationPropertyChangedEventHandler]{ param($s,$e) $global:propE++; $global:names+="$($e.Property.ProgrammaticName)" }
$hS=[System.Windows.Automation.StructureChangedEventHandler]{ param($s,$e) $global:structE++; $global:stypes+="$($e.StructureChangeType)" }
$hF=[System.Windows.Automation.AutomationFocusChangedEventHandler]{ param($s,$e) $global:focusE++ }
$sp='ok';$ss='ok';$sf='ok'
try{[Windows.Automation.Automation]::AddAutomationPropertyChangedEventHandler($root,$Tree::Subtree,$hP,[Windows.Automation.AutomationElement]::NameProperty,[Windows.Automation.AutomationElement]::IsEnabledProperty)}catch{$sp="ERR:$_"}
try{[Windows.Automation.Automation]::AddStructureChangedEventHandler($root,$Tree::Subtree,$hS)}catch{$ss="ERR:$_"}
try{[Windows.Automation.Automation]::AddAutomationFocusChangedEventHandler($hF)}catch{$sf="ERR:$_"}
Write-Output ("SUBSCRIBE prop=$sp struct=$ss focus=$sf")
# trigger: invoke Run (执行查询) -> Stop enabled change; also invoke API module tab.
$runName=-join (0x6267,0x884C,0x67E5,0x8BE2|%{[char]$_})
$all=$root.FindAll($Tree::Descendants,[Windows.Automation.Condition]::TrueCondition); $run=$null
foreach($n in $all){ if($n.Current.Name -eq $runName){ $run=$n } }
$invokeHr='n/a'; if($run){ try{ $run.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke(); $invokeHr='invoked' }catch{ $invokeHr="ERR:$_" } }
$deadline=[DateTime]::UtcNow.AddMilliseconds(4000)
while([DateTime]::UtcNow -lt $deadline){ [System.Windows.Forms.Application]::DoEvents(); Start-Sleep -Milliseconds 40 }
Write-Output ("TRIGGER runFound=$([bool]$run) invoke=$invokeHr")
Write-Output ("RECEIVED property=$propE structure=$structE focus=$focusE")
Write-Output ("PROP_NAMES=$($names -join ',')")
Write-Output ("STRUCT_TYPES=$($stypes -join ',')")
try{[Windows.Automation.Automation]::RemoveAutomationPropertyChangedEventHandler($root,$hP)}catch{}
try{[Windows.Automation.Automation]::RemoveStructureChangedEventHandler($root,$hS)}catch{}
try{[Windows.Automation.Automation]::RemoveAutomationFocusChangedEventHandler($hF)}catch{}
[void][U]::PostMessage($h,0x10,[IntPtr]::Zero,[IntPtr]::Zero); if(!$p.WaitForExit(8000)){Stop-Process -Id $p.Id -Force}
Write-Output "D2_DONE"
