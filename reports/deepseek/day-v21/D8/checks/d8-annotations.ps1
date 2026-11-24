param([string]$Exe)
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type @"
using System;using System.Runtime.InteropServices;
public static class U{ public delegate bool EP(IntPtr w,IntPtr c);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
 [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
 [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr a,IntPtr b);
 public static IntPtr FindTop(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}}
"@
$AE=[Windows.Automation.AutomationElement]; $Tree=[Windows.Automation.TreeScope]
$p=Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720','-uia-experimental') -WindowStyle Hidden -PassThru
Start-Sleep -Milliseconds 1600; $h=[U]::FindTop($p.Id); $root=$AE::FromHandle($h)
$all=$root.FindAll($Tree::Descendants,[Windows.Automation.Condition]::TrueCondition)
Write-Output ("NODE_COUNT=$($all.Count) root='{0}'" -f $root.Current.Name)
foreach($n in $all){ try{ Write-Output ("NODE name='{0}' type={1} enabled={2} focusable={3}" -f $n.Current.Name,$n.Current.ControlType.ProgrammaticName,$n.Current.IsEnabled,$n.Current.IsKeyboardFocusable) }catch{ Write-Output "NODE read-err" } }
[void][U]::PostMessage($h,0x10,[IntPtr]::Zero,[IntPtr]::Zero); if(!$p.WaitForExit(6000)){Stop-Process -Id $p.Id -Force}
Write-Output "D8_DONE"
