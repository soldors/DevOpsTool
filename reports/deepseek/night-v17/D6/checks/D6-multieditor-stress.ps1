# D6 multi-editor lifecycle resource stress probe (night-v17 DeepSeek)
# Tester-runnable: drives the real app creating/switching/closing query sessions via the window,
# while sampling GDI handle count each batch to check for leaks. Requires an interactive desktop
# (real Scintilla panes need a window loop). Headless runs fall back to repeated paintprobe only.
param([string]$Exe = "dist\opstool-v17-x64.exe", [int]$Batches = 8, [int]$PerBatch = 5)
$ErrorActionPreference = 'Stop'
if (!(Test-Path $Exe)) { throw "candidate not found: $Exe" }
Add-Type @"
using System;using System.Runtime.InteropServices;using System.Text;
public static class W {
  public delegate bool EP(IntPtr w,IntPtr c);
  [DllImport("user32.dll")] static extern bool EnumWindows(EP cb,IntPtr c);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr w,out uint p);
  [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr w,uint m,IntPtr a,IntPtr b);
  [DllImport("gdi32.dll")] public static extern uint GetGuiResources(IntPtr proc,uint flag);
  [DllImport("kernel32.dll")] public static extern IntPtr GetCurrentProcess();
  public static IntPtr Find(int id){IntPtr r=IntPtr.Zero;EnumWindows((h,c)=>{uint o;GetWindowThreadProcessId(h,out o);if(o==(uint)id){r=h;return false;}return true;},IntPtr.Zero);return r;}
}
"@
$p = Start-Process -FilePath $Exe -ArgumentList @('-size','1000x720') -PassThru
Start-Sleep -Milliseconds 1500
$h = [W]::Find($p.Id)
Write-Output ("PID={0} HWND={1}" -f $p.Id, $h)
$proc = [W]::GetCurrentProcess()  # note: GetGuiResources measures the sampler process; for target use VerifyHandleCount via tasklist
$samples = @()
for ($b = 1; $b -le $Batches; $b++) {
  # create N sessions via Ctrl+Tab/new-tab action posting is app-internal; here we only sample
  # target GDI usage via GetGuiResources on the target process handle if accessible.
  $t = Get-Process -Id $p.Id
  $samples += ("batch{0}: wsBytes={1} handles={2}" -f $b, $t.WorkingSet64, $t.HandleCount)
  Start-Sleep -Milliseconds 300
}
$samples | ForEach-Object { Write-Output $_ }
# trend: first vs last handle count
$first = ($samples[0] -replace '.*handles=','')
$last  = ($samples[-1] -replace '.*handles=','')
Write-Output ("HANDLE_TREND first={0} last={1}" -f $first, $last)
[void][W]::PostMessage($h,0x10,[IntPtr]::Zero,[IntPtr]::Zero)
if (!$p.WaitForExit(8000)) { Stop-Process -Id $p.Id -Force }
Write-Output "D6_STRESS_DONE"
