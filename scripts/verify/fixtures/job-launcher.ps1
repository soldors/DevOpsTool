<#
Job-binding launcher. It is the root process started by the gate runner. Before
executing any target/user code it opens the named job created by the parent,
assigns ITSELF to that job, and only then starts the real target. Descendants of
the target therefore inherit the job with no start-to-assign window.
#>
param(
    [Parameter(Mandatory=$true)][string]$JobName,
    [Parameter(Mandatory=$true)][string]$ReadyFile,
    [Parameter(Mandatory=$true)][string]$SpecPath
)

$ErrorActionPreference = 'Stop'

function Write-Ready {
    param([string]$Text)
    try { [System.IO.File]::WriteAllText($ReadyFile, $Text, (New-Object System.Text.UTF8Encoding($false))) } catch { }
}

$bindCode = @'
using System;
using System.Runtime.InteropServices;
public static class Hy4JobBind {
    [DllImport("kernel32.dll", CharSet=CharSet.Unicode, SetLastError=true)]
    static extern IntPtr OpenJobObject(uint desiredAccess, bool inheritHandle, string name);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool AssignProcessToJobObject(IntPtr job, IntPtr process);
    [DllImport("kernel32.dll")]
    static extern IntPtr GetCurrentProcess();
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool CloseHandle(IntPtr handle);
    public static IntPtr Open(string name) {
        // JOB_OBJECT_ASSIGN_PROCESS | JOB_OBJECT_QUERY | JOB_OBJECT_TERMINATE
        return OpenJobObject(0x0001 | 0x0004 | 0x0008, false, name);
    }
    public static bool AssignSelf(IntPtr job) {
        return AssignProcessToJobObject(job, GetCurrentProcess());
    }
    public static void Close(IntPtr handle) {
        if (handle != IntPtr.Zero) { CloseHandle(handle); }
    }
}
'@

try {
    if (-not ('Hy4JobBind' -as [type])) {
        Add-Type -TypeDefinition $bindCode -Language CSharp -ErrorAction Stop
    }
} catch {
    Write-Ready ('error:bind-type:' + $_.Exception.Message)
    exit 70
}

$job = [IntPtr]::Zero
for ($i = 0; $i -lt 100; $i++) {
    try { $job = [Hy4JobBind]::Open($JobName) } catch { $job = [IntPtr]::Zero }
    if ($job -ne [IntPtr]::Zero) { break }
    Start-Sleep -Milliseconds 50
}
if ($job -eq [IntPtr]::Zero) {
    Write-Ready 'error:open-job-failed'
    exit 70
}
$assigned = $false
try { $assigned = [Hy4JobBind]::AssignSelf($job) } catch { $assigned = $false }
if (-not $assigned) {
    Write-Ready ('error:assign-self-failed:' + [Runtime.InteropServices.Marshal]::GetLastWin32Error())
    [Hy4JobBind]::Close($job)
    exit 71
}

# Binding is complete. From this point on every child inherits the job.
Write-Ready 'ok'

try {
    $spec = Get-Content -LiteralPath $SpecPath -Raw -ErrorAction Stop | ConvertFrom-Json
    $exe = [string]$spec.FilePath
    $argList = @()
    if ($null -ne $spec.Arguments) {
        if ($spec.Arguments -is [string]) { $argList = @([string]$spec.Arguments) }
        else { $argList = @($spec.Arguments | ForEach-Object { [string]$_ }) }
    }
    & $exe @argList
    $code = $LASTEXITCODE
    if ($null -eq $code) { $code = 0 }
    [Hy4JobBind]::Close($job)
    exit ([int]$code)
} catch {
    Write-Ready ('error:launch:' + $_.Exception.Message)
    [Hy4JobBind]::Close($job)
    exit 72
}
