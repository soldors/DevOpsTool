param([string]$Exe)
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type @"
using System;using System.Runtime.InteropServices;
public static class U{ public delegate bool EP(IntPtr w,IntPtr c);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
 [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr w);
 public static IntPtr FindTop(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}}
"@
$AE=[Windows.Automation.AutomationElement]; $Tree=[Windows.Automation.TreeScope]
# Positive control: default (non-experimental) app -> native Scintilla child raises standard UIA focus events
$p=Start-Process -FilePath $Exe -ArgumentList @('-size','900x680') -PassThru
Start-Sleep -Milliseconds 1600
$h=[U]::FindTop($p.Id); $root=$AE::FromHandle($h)
$cnt=0; $hf=[System.Windows.Automation.AutomationFocusChangedEventHandler]{ param($s,$e) $script:cnt++ }
try{[Windows.Automation.Automation]::AddAutomationFocusChangedEventHandler($hf)}catch{ "focusSubErr:$_" }
# focus the app + a descendant editable control
[void][U]::SetForegroundWindow($h)
$edits=$root.FindAll($Tree::Descendants,(New-Object Windows.Automation.PropertyCondition([Windows.Automation.AutomationElement]::IsKeyboardFocusableProperty,$true)))
foreach($ed in $edits){ try{ $ed.SetFocus() }catch{}; Start-Sleep -Milliseconds 150 }
Write-Output ("POSCTRL(default-app) focusable=$($edits.Count) focus_events=$cnt")
Write-Output ("POSITIVE_CONTROL_EVENTS={0}" -f ($cnt -gt 0))
try{[Windows.Automation.Automation]::RemoveAutomationFocusChangedEventHandler($hf)}catch{}
[void]$p.CloseMainWindow(); if(!$p.WaitForExit(6000)){ Stop-Process -Id $p.Id -Force }
