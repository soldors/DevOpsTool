# D1 fixed UIA external event probe (day-v19 DeepSeek)
# Fixes the day-v18 D9 probe: (1) correct property-changed subscription overload (element, scope,
# handler, PropertyId[]); (2) adds a POSITIVE CONTROL (Notepad's native EDIT control) to prove the
# subscription+callback pipeline actually receives events; then measures whether OpsTool's provider
# (experimental on) raises focus/property/structure events.
param([Parameter(Mandatory)][string]$Exe)
$ErrorActionPreference='Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, WindowsBase
Add-Type @"
using System;using System.Runtime.InteropServices;using System.Text;
public static class U{
  public delegate bool EP(IntPtr w,IntPtr c);
  [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr w);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr a,IntPtr b);
  public static IntPtr FindTop(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}
}
"@
$AE=[Windows.Automation.AutomationElement]
$Tree=[Windows.Automation.TreeScope]
$Cond=[Windows.Automation.Condition]::TrueCondition

# --- Positive control: Notepad native EDIT raises standard UIA events ---
Write-Output "=== POSITIVE CONTROL (Notepad) ==="
$np=Start-Process notepad.exe -PassThru
$hNp=[IntPtr]::Zero; $dl=[DateTime]::UtcNow.AddSeconds(6)
do{ Start-Sleep -Milliseconds 200; $hNp=[U]::FindTop($np.Id) }while($hNp -eq [IntPtr]::Zero -and [DateTime]::UtcNow -lt $dl)
if($hNp -eq [IntPtr]::Zero){ Write-Output "POSCTRL_SKIP notepad-window-not-found"; try{Stop-Process -Id $np.Id -Force}catch{} } else {
$rootNp=$AE::FromHandle($hNp)
$edit=$rootNp.FindFirst($Tree::Descendants,(New-Object Windows.Automation.PropertyCondition([Windows.Automation.AutomationElement]::ControlTypeProperty,[Windows.Automation.ControlType]::Document)))
if(-not $edit){ $edit=$rootNp.FindFirst($Tree::Descendants,(New-Object Windows.Automation.PropertyCondition([Windows.Automation.AutomationElement]::ControlTypeProperty,[Windows.Automation.ControlType]::Edit))) }
$npFocus=0; $npProp=0
$hF=[System.Windows.Automation.AutomationFocusChangedEventHandler]{ param($s,$e) $script:npFocus++ }
$hP=[System.Windows.Automation.AutomationPropertyChangedEventHandler]{ param($s,$e) $script:npProp++ }
$props=@([Windows.Automation.AutomationElement]::NameProperty,[Windows.Automation.AutomationElement]::ValuePattern,[Windows.Automation.AutomationElement]::IsEnabledProperty)
$focusSub='ok'; $propSub='ok'
try{ [Windows.Automation.Automation]::AddAutomationFocusChangedEventHandler($hF) }catch{ $focusSub="ERR:$_" }
try{ [Windows.Automation.Automation]::AddAutomationPropertyChangedEventHandler($rootNp,$Tree::Subtree,$hP,[Windows.Automation.AutomationElement]::NameProperty) }catch{ $propSub="ERR:$_" }
# trigger: focus notepad edit + type via SetFocus pattern
if($edit){ try{ $edit.SetFocus() }catch{}; [void][U]::SetForegroundWindow($hNp); Start-Sleep -Milliseconds 500 }
Write-Output ("POSCTRL focusSub=$focusSub propSub=$propSub editFound=$([bool]$edit) events focus=$npFocus property=$npProp")
$posFired = ($npFocus + $npProp) -gt 0
Write-Output ("POSITIVE_CONTROL_EVENTS={0}" -f $posFired)
try{[Windows.Automation.Automation]::RemoveAutomationFocusChangedEventHandler($hF)}catch{}
try{[Windows.Automation.Automation]::RemoveAutomationPropertyChangedEventHandler($rootNp,$hP)}catch{}
try{ Stop-Process -Id $np.Id -Force }catch{}
}

# --- Subject: OpsTool experimental provider ---
Write-Output "=== SUBJECT (OpsTool -uia-experimental) ==="
$p=Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720','-uia-experimental') -WindowStyle Hidden -PassThru
Start-Sleep -Milliseconds 1500
$h=[U]::FindTop($p.Id); $root=$AE::FromHandle($h)
$subFocus=0; $subProp=0; $subStruct=0
$hF2=[System.Windows.Automation.AutomationFocusChangedEventHandler]{ param($s,$e) $script:subFocus++ }
$hP2=[System.Windows.Automation.AutomationPropertyChangedEventHandler]{ param($s,$e) $script:subProp++ }
$hS2=[System.Windows.Automation.StructureChangedEventHandler]{ param($s,$e) $script:subStruct++ }
$f2='ok';$p2='ok';$s2='ok'
try{[Windows.Automation.Automation]::AddAutomationFocusChangedEventHandler($hF2)}catch{$f2="ERR:$_"}
try{[Windows.Automation.Automation]::AddAutomationPropertyChangedEventHandler($root,$Tree::Subtree,$hP2,[Windows.Automation.AutomationElement]::NameProperty)}catch{$p2="ERR:$_"}
try{[Windows.Automation.Automation]::AddStructureChangedEventHandler($root,$Tree::Subtree,$hS2)}catch{$s2="ERR:$_"}
# trigger: invoke module tab 'API 调试'
$api='API '+(-join (0x8C03,0x8BD5|%{[char]$_}))
$all=$root.FindAll($Tree::Descendants,$Cond); $node=$null
foreach($n in $all){ if($n.Current.Name -eq $api){ $node=$n } }
if($node){ try{ $node.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke() }catch{ Write-Output "invoke-err: $_" } }
Start-Sleep -Milliseconds 1500
Write-Output ("SUBJECT focusSub=$f2 propSub=$p2 structSub=$s2")
Write-Output ("SUBJECT_EVENT_COUNTS focus={0} property={1} structure={2}" -f $subFocus,$subProp,$subStruct)
Write-Output ("SUBJECT_EVENTS_FIRED={0}" -f (($subFocus+$subProp+$subStruct) -gt 0))
try{[Windows.Automation.Automation]::RemoveAutomationFocusChangedEventHandler($hF2)}catch{}
try{[Windows.Automation.Automation]::RemoveAutomationPropertyChangedEventHandler($root,$hP2)}catch{}
try{[Windows.Automation.Automation]::RemoveStructureChangedEventHandler($root,$hS2)}catch{}
[void][U]::PostMessage($h,0x10,[IntPtr]::Zero,[IntPtr]::Zero)
if(!$p.WaitForExit(8000)){ Stop-Process -Id $p.Id -Force }
Write-Output "D1_PROBE_DONE"

