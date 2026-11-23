param(
    [Parameter(Mandatory)][string]$X64,
    [Parameter(Mandatory)][string]$X86
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class UiProbe {
    public delegate bool EnumProc(IntPtr hwnd, IntPtr context);
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc cb, IntPtr p);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr hwnd, out uint process);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hwnd, uint message, IntPtr w, IntPtr l);
    public static IntPtr Window(int id) {
        IntPtr result = IntPtr.Zero;
        EnumWindows((hwnd,p) => {
            uint owner;
            GetWindowThreadProcessId(hwnd, out owner);
            if (owner != (uint)id) return true;
            result = hwnd;
            return false;
        }, IntPtr.Zero);
        return result;
    }
}
"@
$candidates = [ordered]@{ x64 = $X64; x86 = $X86 }
foreach ($arch in $candidates.Keys) {
 foreach ($mode in 'off','on') {
  $file = (Resolve-Path -LiteralPath $candidates[$arch]).Path
  $argv = @('-size','1000x720')
  if ($mode -eq 'on') { $argv += '-uia-experimental' }
  $process = Start-Process -FilePath $file -ArgumentList $argv -PassThru -WindowStyle Hidden
  $hwnd = [IntPtr]::Zero
  try {
   $deadline = [DateTime]::UtcNow.AddSeconds(8)
   do {
    Start-Sleep -Milliseconds 150
    $hwnd = [UiProbe]::Window($process.Id)
   } while ($hwnd -eq [IntPtr]::Zero -and -not $process.HasExited -and [DateTime]::UtcNow -lt $deadline)
   if ($hwnd -eq [IntPtr]::Zero) { throw "Window inaccessible for $arch/$mode" }
   $element = [Windows.Automation.AutomationElement]::FromHandle($hwnd)
   $result = $element.Current.HelpText
   $hasExperimentalRoot = $result -like 'OpsTool *' -and $element.Current.Name -like 'OpsTool *'
   if (($mode -eq 'on') -ne $hasExperimentalRoot) {
    throw "Wrong provider at $arch/$mode (name=$($element.Current.Name); HelpText=$result)"
   }
   Write-Output "UIA_CLIENT PASS $arch/$mode (name=$($element.Current.Name); HelpText=$result)"
   [void][UiProbe]::PostMessage($hwnd,0x10,[IntPtr]::Zero,[IntPtr]::Zero)
   if (-not $process.WaitForExit(8000) -or $process.ExitCode -ne 0) { throw "Failed graceful exit for $arch/$mode" }
  } finally {
   if (-not $process.HasExited) { Stop-Process -InputObject $process -ErrorAction SilentlyContinue }
  }
 }
}
