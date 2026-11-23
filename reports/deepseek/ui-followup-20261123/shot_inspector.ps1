param(
  [string]$Exe = ".\opstool_test.exe",
  [string]$Out = "shot.png",
  [string]$Theme = "light",
  [string]$Size = "1440x900",
  [int]$Dpi = 96,
  [string[]]$Extra = @()
)
# Capture SQL inspector with a selected row: start with -inspector, then post
# WM_KEYDOWN VK_DOWN to the main HWND so onKeyDown selects result row 0, then capture.
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
if (-not ('OpsCap2' -as [type])) {
Add-Type @"
using System;using System.Text;using System.Runtime.InteropServices;
public static class OpsCap2{
 public struct R{public int L,T,Ri,B;} public struct P{public int X,Y;}
 delegate bool EP(IntPtr w,IntPtr u);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr u);
 [DllImport("user32.dll")] static extern int GetWindowThreadProcessId(IntPtr w,out int id);
 [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr w,StringBuilder s,int n);
 [DllImport("user32.dll")] static extern IntPtr SetThreadDpiAwarenessContext(IntPtr c);
 [DllImport("user32.dll")] static extern bool GetClientRect(IntPtr w,out R r);
 [DllImport("user32.dll")] static extern bool ClientToScreen(IntPtr w,ref P p);
 [DllImport("user32.dll")] static extern bool SetWindowPos(IntPtr w,IntPtr a,int x,int y,int cx,int cy,uint f);
 [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr w);
 [DllImport("user32.dll")] public static extern bool BringWindowToTop(IntPtr w);
 [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr wp,IntPtr lp);
 public static IntPtr Find(int pid){IntPtr f=IntPtr.Zero;EnumWindows((w,_)=>{int o;GetWindowThreadProcessId(w,out o);var n=new StringBuilder(64);GetClassName(w,n,n.Capacity);if(o==pid&&n.ToString()=="OpsToolWorkbench"){f=w;return false;}return true;},IntPtr.Zero);return f;}
 public static R Client(IntPtr w){var prev=SetThreadDpiAwarenessContext(new IntPtr(-4));try{SetWindowPos(w,new IntPtr(-1),8,8,0,0,0x11);BringWindowToTop(w);SetForegroundWindow(w);R a;var o=new P();GetClientRect(w,out a);ClientToScreen(w,ref o);a.L+=o.X;a.Ri+=o.X;a.T+=o.Y;a.B+=o.Y;return a;}finally{if(prev!=IntPtr.Zero)SetThreadDpiAwarenessContext(prev);}}
}
"@
}
$argl=@('-render','gdi','-module','sql','-theme',$Theme,'-size',$Size,'-forcedpi',$Dpi,'-inspector')+$Extra
$p=Start-Process -FilePath (Resolve-Path $Exe).Path -ArgumentList $argl -PassThru
try{
 $w=[IntPtr]::Zero
 for($i=0;$i -lt 30 -and $w -eq [IntPtr]::Zero;$i++){Start-Sleep -Milliseconds 100;$w=[OpsCap2]::Find($p.Id)}
 if($w -eq [IntPtr]::Zero){throw 'no window'}
 Start-Sleep -Milliseconds 900
 # VK_DOWN (0x28) to main HWND -> onKeyDown -> onResultRowKey selects row 0
 [void][OpsCap2]::PostMessage($w,0x0100,[IntPtr]0x28,[IntPtr]0)
 Start-Sleep -Milliseconds 250
 [void][OpsCap2]::PostMessage($w,0x0100,[IntPtr]0x28,[IntPtr]0)
 Start-Sleep -Milliseconds 500
 $r=[OpsCap2]::Client($w); Start-Sleep -Milliseconds 200
 $wd=$r.Ri-$r.L; $ht=$r.B-$r.T
 $bmp=[System.Drawing.Bitmap]::new($wd,$ht); $g=[System.Drawing.Graphics]::FromImage($bmp)
 try{$g.CopyFromScreen($r.L,$r.T,0,0,$bmp.Size);$bmp.Save([IO.Path]::GetFullPath($Out),[System.Drawing.Imaging.ImageFormat]::Png);Write-Output "saved $Out ${wd}x${ht}"}
 finally{$g.Dispose();$bmp.Dispose()}
}finally{if(!$p.HasExited){Stop-Process -Id $p.Id}}
