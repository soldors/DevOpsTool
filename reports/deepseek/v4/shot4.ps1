param(
  [string]$Out = "shot.png",
  [string]$Theme = "light",
  [int]$Wait = 2200,
  [string]$Extra = "",
  [switch]$Full,
  [string]$Class = "OpsToolWorkbench",
  [string]$Exe = "",
  [string]$WorkDir = ""
)
if (-not $Exe) { $Exe = (Join-Path (Get-Location).Path "opstool_test.exe") }
if (-not $WorkDir) { $WorkDir = Split-Path -Parent $Exe }
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public class W4 {
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int n);
  [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int w, int ht, uint f);
  [DllImport("user32.dll")] public static extern bool BringWindowToTop(IntPtr h);
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr p);
  [DllImport("user32.dll")] public static extern int GetWindowThreadProcessId(IntPtr h, out int pid);
  public delegate bool EnumProc(IntPtr h, IntPtr p);
  public struct RECT { public int Left, Top, Right, Bottom; }
  public static IntPtr FindByPid(int target, string cls) {
    IntPtr found = IntPtr.Zero;
    EnumWindows((h, p) => {
      int pid; GetWindowThreadProcessId(h, out pid);
      if (pid != target || !IsWindowVisible(h)) return true;
      var sb = new StringBuilder(256); GetClassName(h, sb, 256);
      if (sb.ToString() == cls) { found = h; return false; }
      return true;
    }, IntPtr.Zero);
    return found;
  }
}
"@
$argl = @("-render","gdi","-theme",$Theme)
if ($Extra) { $argl += $Extra.Split(' ') }
$p = Start-Process -FilePath $Exe -WorkingDirectory $WorkDir -ArgumentList $argl -PassThru
Start-Sleep -Milliseconds 1500
$h = [W4]::FindByPid($p.Id, $Class)
if ($h -eq [IntPtr]::Zero) { Start-Sleep -Milliseconds 1200; $h = [W4]::FindByPid($p.Id, $Class) }
if ($h -eq [IntPtr]::Zero) { Write-Host "window not found"; Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue; exit 1 }
$TOP=[IntPtr](-1); $SWP=[uint32](0x0001 -bor 0x0002 -bor 0x0040)
[void][W4]::SetWindowPos($h,$TOP,8,8,0,0,$SWP)
[void][W4]::ShowWindow($h, 5)
[void][W4]::BringWindowToTop($h)
[void][W4]::SetForegroundWindow($h)
Start-Sleep -Milliseconds $Wait
try {
  if ($Full) {
    $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
    $bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.CopyFromScreen(0, 0, 0, 0, $b.Size)
  } else {
    $h = [W4]::FindByPid($p.Id, $Class)
    $r = New-Object W4+RECT
    [void][W4]::GetWindowRect($h, [ref]$r)
    $w = $r.Right - $r.Left; $ht = $r.Bottom - $r.Top
    if ($w -le 0) { $w = 1280; $ht = 800; $r.Left = 0; $r.Top = 0 }
    $bmp = New-Object System.Drawing.Bitmap $w, $ht
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.CopyFromScreen($r.Left, $r.Top, 0, 0, (New-Object System.Drawing.Size $w, $ht))
  }
  if ([System.IO.Path]::IsPathRooted($Out)) { $destPath = $Out } else { $destPath = Join-Path (Resolve-Path -LiteralPath ".").Path $Out }
  $bmp.Save($destPath)
  $g.Dispose(); $bmp.Dispose()
  Write-Host "saved $Out"
} finally {
  $NOTOP=[IntPtr](-2); [void][W4]::SetWindowPos($h,$NOTOP,0,0,0,0,0x0003)
  Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
}
