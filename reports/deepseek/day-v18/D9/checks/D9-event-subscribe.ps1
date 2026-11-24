# D9 UIA external event subscription probe (day-v18 DeepSeek)
# Launches experimental app, subscribes to FocusChanged + name/enabled property changes from an
# independent process, triggers a module Invoke and (optionally) a run, and records how many events
# actually fire. Distinguishes "enumeration works" from "events actually raised".
param([Parameter(Mandatory)][string]$Exe)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type @"
using System;using System.Runtime.InteropServices;using System.Text;
public static class U{
  public delegate bool EP(IntPtr w,IntPtr c);
  [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr a,IntPtr b);
  public static IntPtr Find(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}
}
"@
$el=[Windows.Automation.AutomationElement]
$p=Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720','-uia-experimental') -WindowStyle Hidden -PassThru
Start-Sleep -Milliseconds 1500
$h=[U]::Find($p.Id); $root=$el::FromHandle($h)
Write-Output ("PID={0} HWND={1} root={2}" -f $p.Id,$h,$root.Current.Name)

$focus=0; $prop=0; $struct=0
$onFocus=[System.Windows.Automation.AutomationFocusChangedEventHandler]{ param($s,$e) $script:focus++ }
$onProp=[System.Windows.Automation.AutomationPropertyChangedEventHandler]{ param($s,$e) $script:prop++ }
$onStruct=[System.Windows.Automation.StructureChangedEventHandler]{ param($s,$e) $script:struct++ }
try { [Windows.Automation.Automation]::AddAutomationFocusChangedEventHandler($onFocus) } catch { Write-Output "focus-sub-err: $_" }
$names=[System.Windows.Automation.AutomationElement]::NameProperty
try { [Windows.Automation.Automation]::AddAutomationPropertyChangedEventHandler($root,$onProp,@($names)) } catch { Write-Output "prop-sub-err: $_" }
try { [Windows.Automation.Automation]::AddStructureChangedEventHandler($root,[Windows.Automation.TreeScope]::Subtree,$onStruct) } catch { Write-Output "struct-sub-err: $_" }

# Trigger: invoke 'API 调试' module tab if present (nav action), then observe events.
$apiName='API '+(-join (0x8C03,0x8BD5|%{[char]$_}))
$all=$root.FindAll([Windows.Automation.TreeScope]::Descendants,[Windows.Automation.Condition]::TrueCondition)
$api=$null; foreach($n in $all){ if($n.Current.Name -eq $apiName){ $api=$n } }
if($api){ try{ $api.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke() } catch { Write-Output "invoke-err: $_" } }
Start-Sleep -Milliseconds 1500

Write-Output ("EVENT_COUNTS focus={0} property={1} structure={2}" -f $focus,$prop,$struct)
$fired = ($focus + $prop + $struct) -gt 0
Write-Output ("EVENTS_FIRED={0}" -f $fired)
try { [Windows.Automation.Automation]::RemoveAutomationFocusChangedEventHandler($onFocus) } catch {}
try { [Windows.Automation.Automation]::RemoveAutomationPropertyChangedEventHandler($root,$onProp) } catch {}
try { [Windows.Automation.Automation]::RemoveStructureChangedEventHandler($root,$onStruct) } catch {}
[void][U]::PostMessage($h,0x10,[IntPtr]::Zero,[IntPtr]::Zero)
if(!$p.WaitForExit(8000)){ Stop-Process -Id $p.Id -Force }
