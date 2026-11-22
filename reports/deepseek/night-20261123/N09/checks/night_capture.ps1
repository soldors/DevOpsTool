param(
    [Parameter(Mandatory)] [string]$Exe,
    [Parameter(Mandatory)] [string]$Out,
    [string]$Module = 'sql',
    [string]$Theme = 'light',
    [string]$Size = '1440x900',
    [int]$Dpi = 96,
    [int]$Wait = 1400,
    [string[]]$Extra = @()
)
# Night capture: like codex/v4 capture but with configurable wait so autorun
# states (empty/fail/slow) complete before screenshot. DPI-aware client capture.
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
if (-not ('OpsNightCapture' -as [type])) {
    Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;
public static class OpsNightCapture {
    public struct RECT { public int Left, Top, Right, Bottom; }
    public struct POINT { public int X, Y; }
    private delegate bool EnumProc(IntPtr w, IntPtr u);
    [DllImport("user32.dll")] private static extern bool EnumWindows(EnumProc cb, IntPtr u);
    [DllImport("user32.dll")] private static extern int GetWindowThreadProcessId(IntPtr w, out int id);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] private static extern int GetClassName(IntPtr w, StringBuilder s, int n);
    [DllImport("user32.dll")] private static extern IntPtr SetThreadDpiAwarenessContext(IntPtr c);
    [DllImport("user32.dll")] private static extern bool GetClientRect(IntPtr w, out RECT r);
    [DllImport("user32.dll")] private static extern bool ClientToScreen(IntPtr w, ref POINT p);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr w);
    [DllImport("user32.dll")] public static extern bool BringWindowToTop(IntPtr w);
    [DllImport("user32.dll")] private static extern bool SetWindowPos(IntPtr w, IntPtr a, int x, int y, int cx, int cy, uint f);
    public static IntPtr Find(int pid) {
        IntPtr f = IntPtr.Zero;
        EnumWindows((w, _) => { int o; GetWindowThreadProcessId(w, out o); var n = new StringBuilder(64); GetClassName(w, n, n.Capacity); if (o==pid && n.ToString()=="OpsToolWorkbench") { f=w; return false; } return true; }, IntPtr.Zero);
        return f;
    }
    public static RECT Client(IntPtr w) {
        var prev = SetThreadDpiAwarenessContext(new IntPtr(-4));
        try {
            if (!SetWindowPos(w, new IntPtr(-1), 8, 8, 0, 0, 0x0011)) throw new InvalidOperationException("pos"); BringWindowToTop(w); SetForegroundWindow(w);
            RECT a; var o = new POINT();
            if (!GetClientRect(w, out a) || !ClientToScreen(w, ref o)) throw new InvalidOperationException("measure");
            a.Left+=o.X; a.Right+=o.X; a.Top+=o.Y; a.Bottom+=o.Y; return a;
        } finally { if (prev != IntPtr.Zero) SetThreadDpiAwarenessContext(prev); }
    }
}
"@
}
$path = (Resolve-Path -LiteralPath $Exe).Path
$argl = @('-render','gdi','-module',$Module,'-theme',$Theme,'-size',$Size,'-forcedpi',$Dpi) + $Extra
$process = Start-Process -FilePath $path -ArgumentList $argl -PassThru
try {
    $window = [IntPtr]::Zero
    for ($i=0; $i -lt 30 -and $window -eq [IntPtr]::Zero; $i++) { Start-Sleep -Milliseconds 100; $window = [OpsNightCapture]::Find($process.Id) }
    if ($window -eq [IntPtr]::Zero) { throw 'window not found' }
    Start-Sleep -Milliseconds $Wait
    $rect = [OpsNightCapture]::Client($window)
    Start-Sleep -Milliseconds 250
    $w = $rect.Right-$rect.Left; $h = $rect.Bottom-$rect.Top
    $bmp = [System.Drawing.Bitmap]::new($w,$h); $g = [System.Drawing.Graphics]::FromImage($bmp)
    try { $g.CopyFromScreen($rect.Left,$rect.Top,0,0,$bmp.Size); $bmp.Save([IO.Path]::GetFullPath($Out),[System.Drawing.Imaging.ImageFormat]::Png); Write-Output "$Module $Theme ${w}x${h} DPI=$Dpi $Out" }
    finally { $g.Dispose(); $bmp.Dispose() }
} finally { if (!$process.HasExited) { Stop-Process -Id $process.Id } }

