param(
    [Parameter(Mandatory)][string]$X64,
    [Parameter(Mandatory)][string]$X86
)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, WindowsBase
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class OpsUiaProbe {
    public delegate bool EnumProc(IntPtr window, IntPtr context);
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc cb, IntPtr context);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, out uint process);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr window, uint message, IntPtr wp, IntPtr lp);
    public static IntPtr FindWindowByProcess(int id) {
        IntPtr result = IntPtr.Zero;
        EnumWindows((handle, context) => {
            uint owner;
            GetWindowThreadProcessId(handle, out owner);
            if (owner != (uint)id) return true;
            result = handle;
            return false;
        }, IntPtr.Zero);
        return result;
    }
}
"@
$element = [Windows.Automation.AutomationElement]
$scope = [Windows.Automation.TreeScope]::Descendants
$all = [Windows.Automation.Condition]::TrueCondition
$raw = [Windows.Automation.TreeWalker]::RawViewWalker
$invoke = [Windows.Automation.InvokePattern]::Pattern

function Get-Nodes($root) {
    $deadline = [DateTime]::UtcNow.AddSeconds(2)
    do {
        try {
            $result = @{}
            foreach ($node in $root.FindAll($scope, $all)) {
                if ($node.Current.NativeWindowHandle -eq 0 -and $node.Current.Name) {
                    $result[$node.Current.Name] = $node
                }
            }
            return $result
        } catch [Windows.Automation.ElementNotAvailableException] {
            if ([DateTime]::UtcNow -ge $deadline) { throw }
            Start-Sleep -Milliseconds 35
        }
    } while ($true)
}

function Wait-Node($root, [string]$name, [bool]$enabled) {
    $deadline = [DateTime]::UtcNow.AddSeconds(5)
    do {
        $node = (Get-Nodes $root)[$name]
        if ($node -and $node.Current.IsEnabled -eq $enabled) { return $node }
        Start-Sleep -Milliseconds 35
    } while ([DateTime]::UtcNow -lt $deadline)
    throw "Timed out waiting for node '$name', enabled=$enabled"
}

$runName = -join (0x6267,0x884C,0x67E5,0x8BE2 | ForEach-Object { [char]$_ })
$stopName = -join (0x505C,0x6B62 | ForEach-Object { [char]$_ })
$sqlName = 'SQL ' + (-join (0x5DE5,0x4F5C,0x53F0 | ForEach-Object { [char]$_ }))
$apiName = 'API ' + (-join (0x8C03,0x8BD5 | ForEach-Object { [char]$_ }))
$candidates = [ordered]@{ x64 = $X64; x86 = $X86 }
foreach ($arch in $candidates.Keys) {
    foreach ($mode in 'default','invoke','cancel') {
        $arguments = @('-size','1000x720')
        if ($mode -ne 'default') { $arguments += '-uia-experimental' }
        if ($mode -eq 'cancel') { $arguments += '-autorun','timeout' }
        $process = Start-Process -FilePath (Resolve-Path -LiteralPath $candidates[$arch]).Path -ArgumentList $arguments -WindowStyle Hidden -PassThru
        $hwnd = [IntPtr]::Zero
        try {
            $deadline = [DateTime]::UtcNow.AddSeconds(8)
            do {
                Start-Sleep -Milliseconds 60
                $hwnd = [OpsUiaProbe]::FindWindowByProcess($process.Id)
            } while ($hwnd -eq [IntPtr]::Zero -and -not $process.HasExited -and [DateTime]::UtcNow -lt $deadline)
            if ($hwnd -eq [IntPtr]::Zero) { throw "Cannot find $arch/$mode window" }
            $root = $element::FromHandle($hwnd)
            if ($mode -eq 'default') {
                if ((Get-Nodes $root).ContainsKey($runName)) { throw 'Virtual actions are exposed without opt-in' }
            } elseif ($mode -eq 'invoke') {
                $nodes = Get-Nodes $root
                if ($nodes.Count -lt 8 -or !$nodes[$apiName] -or !$nodes[$sqlName]) { throw "Virtual controls missing: $($nodes.Keys -join ', ')" }
                $run = Wait-Node $root $runName $true
                $parent = $raw.GetParent($run)
                $firstId = $run.GetRuntimeId() -join ','
                $againId = (Get-Nodes $root)[$runName].GetRuntimeId() -join ','
                if (!$firstId -or $firstId -ne $againId -or $parent.Current.NativeWindowHandle -ne $hwnd.ToInt32()) {
                    throw 'Unstable RuntimeID or fragment parent'
                }
                $rect = $run.Current.BoundingRectangle
                if ($rect.IsEmpty -or $rect.Width -le 0 -or $rect.Height -le 0) { throw 'Empty virtual button bounds' }
                Write-Output "UIA $arch controls=$($nodes.Count), root=$($root.Current.Name), run=$firstId, bounds=$rect"
                $nodes[$apiName].GetCurrentPattern($invoke).Invoke()
                $limit = [DateTime]::UtcNow.AddSeconds(4)
                while ((Get-Nodes $root).ContainsKey($runName) -and [DateTime]::UtcNow -lt $limit) {
                    Start-Sleep -Milliseconds 35
                }
                if ((Get-Nodes $root).ContainsKey($runName)) { throw 'API navigation did not execute' }
                $sqlNode = (Get-Nodes $root)[$sqlName]
                $sqlNode.GetCurrentPattern($invoke).Invoke()
                $run = Wait-Node $root $runName $true
                if (($run.GetRuntimeId() -join ',') -eq $firstId) { throw 'Retired virtual node ID was reused' }
                $run.GetCurrentPattern($invoke).Invoke()
                [void](Wait-Node $root $stopName $true)
                [void](Wait-Node $root $runName $true)
            } else {
                $stop = Wait-Node $root $stopName $true
                $stopId = $stop.GetRuntimeId() -join ','
                $cancel = [Diagnostics.Stopwatch]::StartNew()
                $stop.GetCurrentPattern($invoke).Invoke()
                [void](Wait-Node $root $runName $true)
                $disabledStop = Wait-Node $root $stopName $false
                if (($disabledStop.GetRuntimeId() -join ',') -eq $stopId -or $cancel.ElapsedMilliseconds -gt 1400) {
                    throw 'Cancellation did not retire the running Stop node promptly'
                }
                Write-Output "UIA $arch canceled in $($cancel.ElapsedMilliseconds) ms"
            }
            Write-Output "UIA_CLIENT PASS $arch/$mode"
            [void][OpsUiaProbe]::PostMessage($hwnd, 0x10, [IntPtr]::Zero, [IntPtr]::Zero)
            if (!$process.WaitForExit(8000) -or $process.ExitCode -ne 0) { throw "Close failed for $arch/$mode" }
        } finally {
            if (!$process.HasExited) { Stop-Process -InputObject $process -ErrorAction SilentlyContinue }
        }
    }
}
