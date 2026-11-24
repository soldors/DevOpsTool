param([string]$Exe)
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type @"
using System;using System.Runtime.InteropServices;
public static class U{ public delegate bool EP(IntPtr w,IntPtr c);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
 public static IntPtr FindTop(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}}
"@
$AE=[Windows.Automation.AutomationElement]; $Tree=[Windows.Automation.TreeScope]
$p=Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720','-uia-experimental') -WindowStyle Hidden -PassThru
Start-Sleep -Milliseconds 1600
$h=[U]::FindTop($p.Id); $root=$AE::FromHandle($h)
$cnt=0; $names=@()
$hp=[System.Windows.Automation.AutomationPropertyChangedEventHandler]{ param($s,$e) $script:cnt++ }
$f='ok'; try{[Windows.Automation.Automation]::AddAutomationPropertyChangedEventHandler($root,$Tree::Subtree,$hp,[Windows.Automation.AutomationElement]::IsEnabledProperty)}catch{$f="ERR:$_"}
$runName=-join (0x6267,0x884C,0x67E5,0x8BE2|%{[char]$_})   # 执行查询
$all=$root.FindAll($Tree::Descendants,[Windows.Automation.Condition]::TrueCondition); $run=$null
foreach($n in $all){ if($n.Current.Name -eq $runName){ $run=$n } }
if($run){ try{ $run.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke() }catch{Write-Output "invoke-err:$_"} }
Start-Sleep -Milliseconds 1800
Write-Output ("PROP_SUB=$f RUN_FOUND=$([bool]$run) ENABLED_PROP_EVENTS=$cnt")
try{[Windows.Automation.Automation]::RemoveAutomationPropertyChangedEventHandler($root,$hp)}catch{}
[void][U]::FindTop($p.Id); try{ $p.CloseMainWindow() }catch{}; if(!$p.WaitForExit(6000)){ Stop-Process -Id $p.Id -Force }
