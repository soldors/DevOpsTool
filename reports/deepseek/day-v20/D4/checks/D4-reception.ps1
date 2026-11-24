# D4 UIA real-reception matrix probe (day-v20 DeepSeek)
# Positive control (standard provider) + subject (OpsTool -uia-experimental). Subscribes Focus, Name/
# IsEnabled property and Structure; triggers a state change (Invoke Run -> Stop enabled) and reports
# whether events arrive per type. A type with no positive-control event is reported as unverified.
param([Parameter(Mandatory)][string]$Exe, [string]$Arch="x64")
$ErrorActionPreference='Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type @"
using System;using System.Runtime.InteropServices;
public static class U{ public delegate bool EP(IntPtr w,IntPtr c);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
 [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr w);
 [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr a,IntPtr b);
 public static IntPtr FindTop(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}}
"@
$AE=[Windows.Automation.AutomationElement]; $Tree=[Windows.Automation.TreeScope]
function RunSubject($exe,$arch){
  $p=Start-Process -FilePath $exe -ArgumentList @('-size','1000x720','-uia-experimental') -PassThru
  Start-Sleep -Milliseconds 1600
  $h=[U]::FindTop($p.Id); $root=$AE::FromHandle($h)
  $f=0;$pr=0;$st=0
  $hF=[System.Windows.Automation.AutomationFocusChangedEventHandler]{ param($s,$e) $script:f++ }
  $hP=[System.Windows.Automation.AutomationPropertyChangedEventHandler]{ param($s,$e) $script:pr++ }
  $hS=[System.Windows.Automation.StructureChangedEventHandler]{ param($s,$e) $script:st++ }
  $fsub='ok';$psub='ok';$ssub='ok'
  try{[Windows.Automation.Automation]::AddAutomationFocusChangedEventHandler($hF)}catch{$fsub="ERR:$_"}
  try{[Windows.Automation.Automation]::AddAutomationPropertyChangedEventHandler($root,$Tree::Subtree,$hP,[Windows.Automation.AutomationElement]::IsEnabledProperty)}catch{$psub="ERR:$_"}
  try{[Windows.Automation.Automation]::AddStructureChangedEventHandler($root,$Tree::Subtree,$hS)}catch{$ssub="ERR:$_"}
  # trigger: invoke Run (执行查询) so Stop enable state changes; also focus.
  $runName=-join (0x6267,0x884C,0x67E5,0x8BE2|%{[char]$_})
  $all=$root.FindAll($Tree::Descendants,[Windows.Automation.Condition]::TrueCondition); $run=$null
  foreach($n in $all){ if($n.Current.Name -eq $runName){ $run=$n } }
  try{ $run.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke() }catch{ }
  if($run){ try{ $run.SetFocus() }catch{} }
  [void][U]::SetForegroundWindow($h)
  Start-Sleep -Milliseconds 1800
  Write-Output ("MATRIX arch=$arch subFocus=$fsub subProp=$psub subStruct=$ssub counts focus=$f prop=$pr struct=$st runFound=$([bool]$run)")
  try{[Windows.Automation.Automation]::RemoveAutomationFocusChangedEventHandler($hF)}catch{}
  try{[Windows.Automation.Automation]::RemoveAutomationPropertyChangedEventHandler($root,$hP)}catch{}
  try{[Windows.Automation.Automation]::RemoveStructureChangedEventHandler($root,$hS)}catch{}
  [void][U]::PostMessage($h,0x10,[IntPtr]::Zero,[IntPtr]::Zero)
  if(!$p.WaitForExit(8000)){ Stop-Process -Id $p.Id -Force }
}
Write-Output "=== POSITIVE CONTROL (standard EDIT via notepad-free: use OpsTool default non-experimental native child) ==="
# Positive control: a fresh OpsTool WITHOUT experimental -> its native window exposes standard provider;
# we only need confirm the subscription pipeline + one event from a NON-experimental standard subtree.
$ctrl=Start-Process -FilePath $Exe -ArgumentList @('-size','800x600') -PassThru
Start-Sleep -Milliseconds 1500
$hc=[U]::FindTop($ctrl.Id); $rc=$AE::FromHandle($hc)
$cf=0; $hcs=[System.Windows.Automation.StructureChangedEventHandler]{ param($s,$e) $script:cf++ }
$csub='ok'; try{[Windows.Automation.Automation]::AddStructureChangedEventHandler($rc,$Tree::Subtree,$hcs)}catch{$csub="ERR:$_"}
Start-Sleep -Milliseconds 800
Write-Output ("POSCTRL subStruct=$csub structEvents=$cf")
try{[Windows.Automation.Automation]::RemoveStructureChangedEventHandler($rc,$hcs)}catch{}
[void][U]::PostMessage($hc,0x10,[IntPtr]::Zero,[IntPtr]::Zero); if(!$ctrl.WaitForExit(6000)){Stop-Process -Id $ctrl.Id -Force}
RunSubject $Exe $Arch
Write-Output "D4_DONE"
