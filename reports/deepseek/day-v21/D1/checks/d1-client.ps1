# D1 UIA positive-control client (day-v21 DeepSeek) - v2 with STA pumping
param([Parameter(Mandatory)][string]$Exe, [string]$Arch="x64")
$ErrorActionPreference='Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, System.Windows.Forms
Add-Type @"
using System;using System.Runtime.InteropServices;using System.Text;
public static class C{
 [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h,out uint p);
 [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb,IntPtr l);
 public delegate bool EnumProc(IntPtr h,IntPtr l);
 [DllImport("user32.dll",CharSet=CharSet.Unicode)] public static extern int GetClassNameW(IntPtr h,StringBuilder s,int n);
 public static IntPtr FindByClassPid(string cls,int pid){
   IntPtr found=IntPtr.Zero;
   EnumWindows((h,l)=>{ uint p; GetWindowThreadProcessId(h,out p); if(p!=(uint)pid) return true;
     var cn=new StringBuilder(256); GetClassNameW(h,cn,256); if(cn.ToString()==cls){ found=h; return false;} return true; },IntPtr.Zero);
   return found; }
}
"@
$AE=[Windows.Automation.AutomationElement]; $Tree=[Windows.Automation.TreeScope]
$proc=Start-Process -FilePath (Resolve-Path -LiteralPath $Exe).Path -PassThru -WindowStyle Hidden
$h=[IntPtr]::Zero; $limit=[DateTime]::UtcNow.AddSeconds(8)
do{ Start-Sleep -Milliseconds 100; $h=[C]::FindByClassPid('OpsToolDay21UiaPosCtrl',$proc.Id) }while($h -eq [IntPtr]::Zero -and [DateTime]::UtcNow -lt $limit -and -not $proc.HasExited)
if($h -eq [IntPtr]::Zero){ Write-Output "FAIL server-window-not-found pid=$($proc.Id)"; try{Stop-Process -Id $proc.Id -Force}catch{}; exit 2 }
$root=$AE::FromHandle($h)
Write-Output ("BOUND client_pid=$PID server_pid=$($proc.Id) root='{0}' isEnabled={1}" -f $root.Current.Name,$root.Current.IsEnabled)
$global:propE=0;$global:structE=0;$global:focusE=0; $global:names=@(); $global:structTypes=@()
$hP=[System.Windows.Automation.AutomationPropertyChangedEventHandler]{ param($s,$e) $global:propE++; $global:names+="$($e.Property.ProgrammaticName)" }
$hS=[System.Windows.Automation.StructureChangedEventHandler]{ param($s,$e) $global:structE++; $global:structTypes+="$($e.StructureChangeType)" }
$hF=[System.Windows.Automation.AutomationFocusChangedEventHandler]{ param($s,$e) $global:focusE++ }
$subP='ok';$subS='ok';$subF='ok'
try{[Windows.Automation.Automation]::AddAutomationPropertyChangedEventHandler($root,$Tree::Subtree,$hP,[Windows.Automation.AutomationElement]::NameProperty,[Windows.Automation.AutomationElement]::IsEnabledProperty)}catch{$subP="ERR:$_"}
try{[Windows.Automation.Automation]::AddStructureChangedEventHandler($root,$Tree::Subtree,$hS)}catch{$subS="ERR:$_"}
try{[Windows.Automation.Automation]::AddAutomationFocusChangedEventHandler($hF)}catch{$subF="ERR:$_"}
Write-Output ("SUBSCRIBE prop=$subP struct=$subS focus=$subF")
$deadline=[DateTime]::UtcNow.AddMilliseconds(5000)
while([DateTime]::UtcNow -lt $deadline){ [System.Windows.Forms.Application]::DoEvents(); Start-Sleep -Milliseconds 40 }
Write-Output ("RECEIVED property=$propE structure=$structE focus=$focusE")
Write-Output ("PROP_NAMES=$($names -join ',')")
Write-Output ("STRUCT_TYPES=$($structTypes -join ',')")
Write-Output ("POSITIVE_NONZERO_PROP_OR_STRUCT=$((($propE+$structE) -gt 0))")
try{[Windows.Automation.Automation]::RemoveAutomationPropertyChangedEventHandler($root,$hP)}catch{}
try{[Windows.Automation.Automation]::RemoveStructureChangedEventHandler($root,$hS)}catch{}
try{[Windows.Automation.Automation]::RemoveAutomationFocusChangedEventHandler($hF)}catch{}
if(!$proc.HasExited){ if(!$proc.WaitForExit(8000)){ Stop-Process -Id $proc.Id -Force } }
Write-Output ("SERVER_EXIT=$($proc.HasExited)")
Write-Output "D1_DONE"
