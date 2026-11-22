param(
    [Parameter(Mandatory)] [string]$Exe,
    [Parameter(Mandatory)] [string]$Out,
    [string]$Module = 'sql',
    [string]$Theme = 'light',
    [string]$Size = '1440x900',
    [int]$Dpi = 96,
    [string[]]$Extra = @()
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
if (-not ('OpsToolCapture' -as [type])) {
    Add-Type @"
using System;
using System.Text;
using System.Runtime.InteropServices;

public static class OpsToolCapture {
    public struct RECT { public int Left, Top, Right, Bottom; }
    public struct POINT { public int X, Y; }
    private delegate bool EnumWindowsProc(IntPtr window, IntPtr unused);
    [DllImport("user32.dll")] private static extern bool EnumWindows(EnumWindowsProc callback, IntPtr unused);
    [DllImport("user32.dll")] private static extern int GetWindowThreadProcessId(IntPtr window, out int processId);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] private static extern int GetClassName(IntPtr window, StringBuilder text, int size);
    [DllImport("user32.dll")] private static extern bool IsWindowVisible(IntPtr window);
    [DllImport("user32.dll")] private static extern IntPtr SetThreadDpiAwarenessContext(IntPtr context);
    [DllImport("user32.dll")] private static extern bool GetClientRect(IntPtr window, out RECT rect);
    [DllImport("user32.dll")] private static extern bool ClientToScreen(IntPtr window, ref POINT point);
    [DllImport("user32.dll")] private static extern bool SetWindowPos(IntPtr window, IntPtr insertAfter, int x, int y, int w, int h, uint flags);

    public static IntPtr Find(int pid) {
        IntPtr found = IntPtr.Zero;
        EnumWindows((window, _) => {
            int owner;
            GetWindowThreadProcessId(window, out owner);
            if (owner != pid || !IsWindowVisible(window)) return true;
            var name = new StringBuilder(64);
            GetClassName(window, name, name.Capacity);
            if (name.ToString() != "OpsToolWorkbench") return true;
            found = window;
            return false;
        }, IntPtr.Zero);
        return found;
    }

    public static RECT Client(IntPtr window) {
        var previous = SetThreadDpiAwarenessContext(new IntPtr(-4));
        try {
            if (!SetWindowPos(window, new IntPtr(-1), 8, 8, 0, 0, 0x0011)) {
                throw new InvalidOperationException("Could not position the workbench for capture.");
            }
            RECT area;
            var origin = new POINT();
            if (!GetClientRect(window, out area) || !ClientToScreen(window, ref origin)) {
                throw new InvalidOperationException("Could not measure the workbench client area.");
            }
            area.Left += origin.X;
            area.Right += origin.X;
            area.Top += origin.Y;
            area.Bottom += origin.Y;
            return area;
        } finally {
            if (previous != IntPtr.Zero) SetThreadDpiAwarenessContext(previous);
        }
    }
}
"@
}

$path = (Resolve-Path -LiteralPath $Exe).Path
$argsForCapture = @('-render', 'gdi', '-module', $Module, '-theme', $Theme, '-size', $Size, '-forcedpi', $Dpi) + $Extra
$process = Start-Process -FilePath $path -ArgumentList $argsForCapture -PassThru
try {
    $window = [IntPtr]::Zero
    for ($i = 0; $i -lt 30 -and $window -eq [IntPtr]::Zero; $i++) {
        Start-Sleep -Milliseconds 100
        $window = [OpsToolCapture]::Find($process.Id)
    }
    if ($window -eq [IntPtr]::Zero) { throw 'Workbench window did not appear.' }
    $rect = [OpsToolCapture]::Client($window)
    Start-Sleep -Milliseconds 450
    $width = $rect.Right - $rect.Left
    $height = $rect.Bottom - $rect.Top
    $bitmap = [System.Drawing.Bitmap]::new($width, $height)
    $graphics = [System.Drawing.Graphics]::FromImage($bitmap)
    try {
        $graphics.CopyFromScreen($rect.Left, $rect.Top, 0, 0, $bitmap.Size)
        $bitmap.Save([IO.Path]::GetFullPath($Out), [System.Drawing.Imaging.ImageFormat]::Png)
        Write-Output "$Module $Theme ${width}x${height} DPI=$Dpi $Out"
    } finally {
        $graphics.Dispose()
        $bitmap.Dispose()
    }
} finally {
    if (!$process.HasExited) { Stop-Process -Id $process.Id }
}
