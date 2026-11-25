param([string]$Exe)
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
Add-Type @"
using System;using System.Runtime.InteropServices;
public static class U{ public delegate bool EP(IntPtr w,IntPtr c);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
 [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr a,IntPtr b);
 public static IntPtr FindTop(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}}
"@
$p=Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720','-uia-experimental') -WindowStyle Hidden -PassThru
Start-Sleep -Milliseconds 1600; $h=[U]::FindTop($p.Id); $root=[Windows.Automation.AutomationElement]::FromHandle($h)
Write-Output ("PID={0} root='{1}' type={2}" -f $p.Id,$root.Current.Name,$root.Current.ControlType.ProgrammaticName)
$all=$root.FindAll([Windows.Automation.TreeScope]::Descendants,[Windows.Automation.Condition]::TrueCondition)
Write-Output ("NODE_COUNT=$($all.Count)")
foreach($n in $all){ try{ $b=$n.Current.BoundingRectangle; Write-Output ("ANNOT name='{0}' type={1} bounds={2},{3},{4},{5}" -f $n.Current.Name,$n.Current.ControlType.ProgrammaticName,[int]$b.X,[int]$b.Y,[int]$b.Width,[int]$b.Height) }catch{} }
[void][U]::PostMessage($h,0x10,[IntPtr]::Zero,[IntPtr]::Zero); if(!$p.WaitForExit(6000)){Stop-Process -Id $p.Id -Force}
Write-Output "D20_DONE"
