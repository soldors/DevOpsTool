param(
  [string]$Out = "shot.png",
  [string]$Theme = "light",
  [string]$Extra = "",
  [int]$Wait = 2500,
  [switch]$Full
)
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;using System.Text;using System.Runtime.InteropServices;
public class ShotW {
 [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
 [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x,int y,int w,int ht,uint f);
 [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
 [DllImport("user32.dll")] public static extern int GetClassName(IntPtr h, StringBuilder s, int n);
 [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr p);
 [DllImport("user32.dll")] public static extern int GetWindowThreadProcessId(IntPtr h, out int pid);
 public delegate bool EnumProc(IntPtr h, IntPtr p);
 public struct RECT { public int Left,Top,Right,Bottom; }
 public static IntPtr Find(int pid,string cls){IntPtr f=IntPtr.Zero;EnumWindows((h,p)=>{int id;GetWindowThreadProcessId(h,out id);if(id!=pid)return true;var sb=new StringBuilder(256);GetClassName(h,sb,256);if(sb.ToString()==cls){f=h;return false;}return true;},IntPtr.Zero);return f;}
}
"@
$argl = @("-render","gdi","-theme",$Theme)
if ($Extra) { $argl += $Extra.Split(' ') }
$p = Start-Process -FilePath ".\opstool_test.exe" -ArgumentList $argl -PassThru
Start-Sleep -Milliseconds 1800
$h = [ShotW]::Find($p.Id,"OpsToolWorkbench")
if ($h -eq [IntPtr]::Zero) { Start-Sleep -Milliseconds 900; $h = [ShotW]::Find($p.Id,"OpsToolWorkbench") }
if ($h -eq [IntPtr]::Zero) { Write-Host "window not found"; Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue; exit 1 }
$TOP=[IntPtr](-1); $SWP=[uint32](0x0001 -bor 0x0002 -bor 0x0040)
[void][ShotW]::SetWindowPos($h,$TOP,8,8,0,0,$SWP)
[void][ShotW]::SetForegroundWindow($h)
Start-Sleep -Milliseconds $Wait
try {
  if ($Full) {
    $b=[System.Windows.Forms.Screen]::PrimaryScreen.Bounds
    $bmp=New-Object System.Drawing.Bitmap $b.Width,$b.Height
    $g=[System.Drawing.Graphics]::FromImage($bmp); $g.CopyFromScreen(0,0,0,0,$b.Size)
  } else {
    $r=New-Object ShotW+RECT; [void][ShotW]::GetWindowRect($h,[ref]$r)
    $w=$r.Right-$r.Left; $ht=$r.Bottom-$r.Top
    if ($w -le 0) { $w=1280; $ht=800; $r.Left=0; $r.Top=0 }
    $bmp=New-Object System.Drawing.Bitmap $w,$ht
    $g=[System.Drawing.Graphics]::FromImage($bmp); $g.CopyFromScreen($r.Left,$r.Top,0,0,(New-Object System.Drawing.Size $w,$ht))
  }
  $dest=Join-Path (Resolve-Path -LiteralPath ".").Path $Out; $bmp.Save($dest)
  $g.Dispose(); $bmp.Dispose(); Write-Host "saved $Out"
} finally {
  $NOTOP=[IntPtr](-2); [void][ShotW]::SetWindowPos($h,$NOTOP,0,0,0,0,0x0003)
  Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
}
