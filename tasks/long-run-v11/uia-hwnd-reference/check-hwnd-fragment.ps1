param([Parameter(Mandatory)][string]$Exe)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class WindowProbe {
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr FindWindow(string cls, string title);
    [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hwnd, out uint pid);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hwnd, uint msg, IntPtr w, IntPtr l);
}
"@
$process = Start-Process -FilePath (Resolve-Path -LiteralPath $Exe).Path -PassThru -WindowStyle Hidden
$handle = [IntPtr]::Zero
try {
    $limit = [DateTime]::UtcNow.AddSeconds(8)
    do {
        Start-Sleep -Milliseconds 100
        $candidate = [WindowProbe]::FindWindow('OpsToolV11UIAReference', 'UIA proof host')
        [uint32]$pidFound = 0
        if ($candidate -ne [IntPtr]::Zero) {
            [void][WindowProbe]::GetWindowThreadProcessId($candidate, [ref]$pidFound)
            if ($pidFound -eq $process.Id) { $handle = $candidate }
        }
    } while ($handle -eq [IntPtr]::Zero -and [DateTime]::UtcNow -lt $limit -and -not $process.HasExited)
    if ($handle -eq [IntPtr]::Zero) { throw 'Reference window inaccessible' }
    $root = [Windows.Automation.AutomationElement]::FromHandle($handle)
    $result = $root.FindAll([Windows.Automation.TreeScope]::Descendants,[Windows.Automation.Condition]::TrueCondition)
    Write-Output ('root={0}, client PID={1}, server PID={2}, descendants={3}' -f $root.Current.Name,$PID,$process.Id,$result.Count)
    for ($i = 0; $i -lt $result.Count; $i++) {
        $item = $result[$i]
        Write-Output ('child={0}; type={1}; hwnd={2}; id={3}' -f $item.Current.Name,$item.Current.ControlType.ProgrammaticName,$item.Current.NativeWindowHandle,($item.GetRuntimeId() -join ','))
    }
    $walker = [Windows.Automation.TreeWalker]::RawViewWalker
    $node = $walker.GetFirstChild($root)
    $virtual = $null
    while ($node) {
        if ($node.Current.Name -eq 'OpsTool virtual navigation proof') { $virtual = $node; break }
        $node = $walker.GetNextSibling($node)
    }
    if (!$virtual -or $virtual.Current.NativeWindowHandle -ne 0) { throw 'Virtual fragment did not appear under the HWND root' }
    if ($walker.GetParent($virtual).Current.Name -ne $root.Current.Name) { throw 'Unexpected virtual fragment parent' }
    Write-Output 'PASS cross-process virtual child traversal and parent under HWND'
    [void][WindowProbe]::PostMessage($handle,0x10,[IntPtr]::Zero,[IntPtr]::Zero)
    if (!$process.WaitForExit(5000) -or $process.ExitCode -ne 0) { throw 'Reference server exit failed' }
} finally {
    if (!$process.HasExited) { Stop-Process -InputObject $process -ErrorAction SilentlyContinue }
}
