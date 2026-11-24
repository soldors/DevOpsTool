param([string]$Exe)
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type @"
using System;using System.Runtime.InteropServices;
public static class U{ public delegate bool EP(IntPtr w,IntPtr c);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
 [DllImport("user32.dll")] public static extern bool MoveWindow(IntPtr h,int x,int y,int w,int hh,bool r);
 [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr a,IntPtr b);
 public static IntPtr FindTop(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}}
"@
$p=Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720','-uia-experimental') -WindowStyle Hidden -PassThru
Start-Sleep -Milliseconds 1600; $h=[U]::FindTop($p.Id)
function GetRunBtn($hw){ $root=[Windows.Automation.AutomationElement]::FromHandle($hw); $all=$root.FindAll([Windows.Automation.TreeScope]::Descendants,[Windows.Automation.Condition]::TrueCondition); foreach($n in $all){ if($n.Current.Name -eq '执行查询'){ return $n } }; return $null }
$b1=GetRunBtn $h; if($b1 -eq $null){ Write-Output "NO_RUNBTN"; }
$r1=$b1.Current.BoundingRectangle
Write-Output ("BOUNDS_at0 x={0} y={1} w={2} h={3}" -f [int]$r1.X,[int]$r1.Y,[int]$r1.Width,[int]$r1.Height)
$cx=[int]($r1.X+$r1.Width/2); $cy=[int]($r1.Y+$r1.Height/2)
$pt=[Windows.Automation.AutomationElement]::FromPoint([Windows.Point]::new($cx,$cy))
Write-Output ("PROVIDER_POINT name='{0}' type={1}" -f $pt.Current.Name,$pt.Current.ControlType.ProgrammaticName)
# move window +200x+120
[void][U]::MoveWindow($h, 200,120,1000,720,$true); Start-Sleep -Milliseconds 400
$b2=GetRunBtn $h; $r2=$b2.Current.BoundingRectangle
Write-Output ("BOUNDS_moved x={0} y={1}" -f [int]$r2.X,[int]$r2.Y)
Write-Output ("DX={0} DY={1}" -f ([int]$r2.X-[int]$r1.X),([int]$r2.Y-[int]$r1.Y))
[void][U]::PostMessage($h,0x10,[IntPtr]::Zero,[IntPtr]::Zero); if(!$p.WaitForExit(6000)){Stop-Process -Id $p.Id -Force}
Write-Output "D17_DONE"
