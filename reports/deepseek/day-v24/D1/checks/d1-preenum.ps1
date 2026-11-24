param([string]$Exe)
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type @"
using System;using System.Runtime.InteropServices;
public static class U{ public delegate bool EP(IntPtr w,IntPtr c);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
 public static IntPtr FindTop(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}}
"@
$p=Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720','-uia-experimental') -PassThru
Start-Sleep -Milliseconds 1600; $h=[U]::FindTop($p.Id); $root=[Windows.Automation.AutomationElement]::FromHandle($h)
$all=$root.FindAll([Windows.Automation.TreeScope]::Descendants,[Windows.Automation.Condition]::TrueCondition)
Write-Output ("PRE_ENUM pid={0} n={1}" -f $p.Id,$all.Count)
foreach($n in $all){ $rid = ($n.GetRuntimeId() -join ','); Write-Output ("node rid=[{0}] name='{1}'" -f $rid,$n.Current.Name) }
Stop-Process -Id $p.Id -Force
