# capture_attribution.ps1 · night-v30 D44 · 独占前台截图归属校验
#
# 只抓本应用窗口：校验目标窗口 class/title/PID/owner 归属，匹配才输出 GO(capture),否则 REFUSE 退出(不截图/
# 不操作他窗)。归属不稳时安全退出。实际屏幕截图需专用前台(PARTIAL)。
param([string]$Class="",[string]$Title="",[int]$TargetPid=0,[int]$TimeoutMs=3000)
Add-Type @"
using System;using System.Text;using System.Runtime.InteropServices;
public static class C{
 public delegate bool EP(IntPtr h,IntPtr l);
 [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr l);
 [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr h,StringBuilder s,int n);
 [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr h,StringBuilder s,int n);
 [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h,out uint p);
 [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
 public static IntPtr Find(string cls,string title,out string fc,out string ft,out uint pid){
  IntPtr r=IntPtr.Zero;string rc="",rt="";uint rp=0;
  EnumWindows((h,l)=>{ var sb=new StringBuilder(256);GetClassName(h,sb,256);string c=sb.ToString();
   var tb=new StringBuilder(512);GetWindowText(h,tb,512);string t=tb.ToString();bool ok=true;
   if(cls!=""&&c!=cls)ok=false; if(title!=""&&t.IndexOf(title,StringComparison.OrdinalIgnoreCase)<0)ok=false;
   if(ok && !IsWindowVisible(h)) ok=false; if(ok){uint p;GetWindowThreadProcessId(h,out p);r=h;rc=c;rt=t;rp=p;return false;} return true;},IntPtr.Zero);
  fc=rc;ft=rt;pid=rp;return r;}}
"@
$deadline=[DateTime]::UtcNow.AddMilliseconds($TimeoutMs);$h=[IntPtr]::Zero;$fc="";$ft="";[uint32]$fp=0
while([DateTime]::UtcNow -lt $deadline){ $h=[C]::Find($Class,$Title,[ref]$fc,[ref]$ft,[ref]$fp); if($h -ne [IntPtr]::Zero){break}; Start-Sleep -Milliseconds 100 }
if($h -eq [IntPtr]::Zero){ Write-Output "LASTLINE REFUSE reason=gone(timeout) captures=0"; exit 2 }
if($TargetPid -gt 0 -and [int]$fp -ne $TargetPid){ Write-Output "LASTLINE REFUSE reason=pid_mismatch found=$fp want=$TargetPid captures=0"; exit 2 }
if(-not [C]::IsWindowVisible($h)){ Write-Output "LASTLINE REFUSE reason=not_visible captures=0"; exit 2 }
Write-Output ("LASTLINE GO hwnd=0x{0:X} pid={1} class='{2}' title='{3}' captures=0 verify=ok" -f [int64]$h,$fp,$fc,$ft); exit 0

