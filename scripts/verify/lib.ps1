# hy4-windows-verification · shared library
# Reusable regression-gate primitives: env fingerprint, subprocess runner with
# precise process-tree cleanup, go test -json classification, reconciliation.
# PowerShell 5.1 compatible (no ??/?. / ternary / -AsHashtable).

$script:HY4_VERSION = '1.3.0'

# Exit code contract (documented in tasks/hy4-windows-verification/README.md)
$script:HY4_EXIT = @{
    PASS        = 0   # all classified tests pass
    FAIL        = 1   # one or more tests fail / hang / interrupted / not-run
    BAD_INPUT   = 2   # HEAD mismatch, missing path, invalid parameter
    CANDIDATE   = 3   # candidate-only failure or incomplete result detected
    INFRA       = 4   # toolchain/infrastructure unavailable
}

function Write-Hy4 { param([string]$Msg) Write-Host ("[hy4] " + $Msg) }

# Remove lowercase duplicates of proxy vars so Start-Process redirection works.
function Normalize-ProxyEnv {
    foreach ($n in @('http_proxy','https_proxy','no_proxy','all_proxy')) {
        if (Test-Path "Env:$n") { Remove-Item "Env:$n" -ErrorAction SilentlyContinue }
    }
}

# Quote one argument using the Windows CommandLineToArgvW rules. PS 5.1 has no
# ProcessStartInfo.ArgumentList, so the argument vector must be flattened here.
function ConvertTo-ProcessArgument {
    param([string]$Value)
    if ($null -eq $Value) { $Value = '' }
    if ($Value -eq '') { return '""' }
    if ($Value -notmatch '[\s"]') { return $Value }
    $sb = New-Object System.Text.StringBuilder
    [void]$sb.Append([char]34)
    $backslashes = 0
    foreach ($ch in $Value.ToCharArray()) {
        if ($ch -eq [char]92) { $backslashes++; continue }
        if ($ch -eq [char]34) {
            for ($i = 0; $i -lt ($backslashes * 2 + 1); $i++) { [void]$sb.Append([char]92) }
            [void]$sb.Append([char]34)
            $backslashes = 0
        } else {
            for ($i = 0; $i -lt $backslashes; $i++) { [void]$sb.Append([char]92) }
            [void]$sb.Append($ch)
            $backslashes = 0
        }
    }
    for ($i = 0; $i -lt ($backslashes * 2); $i++) { [void]$sb.Append([char]92) }
    [void]$sb.Append([char]34)
    return $sb.ToString()
}

<#
.SYNOPSIS
Kill only the process tree rooted at an exact PID and verify the root is gone.
Returns Ok=$false when the root remains alive (the caller must fail the stage).
#>
function Stop-ProcessTree {
    param([Parameter(Mandatory=$true)][int]$ProcessId)
    $out = ''
    $taskkillExit = $null
    $old = $ErrorActionPreference
    try {
        $ErrorActionPreference = 'Continue'
        $out = (& taskkill /PID $ProcessId /T /F 2>&1 | Out-String).Trim()
        $taskkillExit = $LASTEXITCODE
    } catch {
        $out = [string]$_.Exception.Message
    } finally { $ErrorActionPreference = $old }
    $alive = $true
    for ($i = 0; $i -lt 50; $i++) {
        $alive = [bool](Get-Process -Id $ProcessId -ErrorAction SilentlyContinue)
        if (-not $alive) { break }
        Start-Sleep -Milliseconds 100
    }
    $ok = -not $alive
    return [pscustomobject]@{
        Ok = $ok; RootAlive = $alive; ExitCode = $taskkillExit; Output = $out
        Error = if ($ok) { '' } else { "process tree root $ProcessId still alive after taskkill: $out" }
    }
}

# Read an async stream to completion without deadlocking the exited child.
function Get-CapturedStreamText {
    param($Task, [int]$TimeoutMs = 10000)
    if ($null -eq $Task) { return '' }
    try {
        if ($Task.Wait($TimeoutMs)) { return [string]$Task.Result }
    } catch { }
    return ''
}

# Win32 job object: children inherit the job, so even when the root process
# exits early its descendants can still be enumerated and terminated. Cleanup
# is reported as done only after the job accounting shows zero active processes.
function Initialize-Hy4JobNative {
    if ($script:Hy4JobNativeReady) { return $true }
    if ('Hy4JobNative' -as [type]) { $script:Hy4JobNativeReady = $true; return $true }
    $code = @'
using System;
using System.Runtime.InteropServices;
public static class Hy4JobNative {
    [StructLayout(LayoutKind.Sequential)]
    struct JOBOBJECT_BASIC_LIMIT_INFORMATION {
        public long PerProcessUserTimeLimit;
        public long PerJobUserTimeLimit;
        public uint LimitFlags;
        public UIntPtr MinimumWorkingSetSize;
        public UIntPtr MaximumWorkingSetSize;
        public uint ActiveProcessLimit;
        public UIntPtr Affinity;
        public uint PriorityClass;
        public uint SchedulingClass;
    }
    [StructLayout(LayoutKind.Sequential)]
    struct IO_COUNTERS {
        public ulong ReadOperationCount;
        public ulong WriteOperationCount;
        public ulong OtherOperationCount;
        public ulong ReadTransferCount;
        public ulong WriteTransferCount;
        public ulong OtherTransferCount;
    }
    [StructLayout(LayoutKind.Sequential)]
    struct JOBOBJECT_EXTENDED_LIMIT_INFORMATION {
        public JOBOBJECT_BASIC_LIMIT_INFORMATION BasicLimitInformation;
        public IO_COUNTERS IoInfo;
        public UIntPtr ProcessMemoryLimit;
        public UIntPtr JobMemoryLimit;
        public UIntPtr PeakProcessMemoryUsed;
        public UIntPtr PeakJobMemoryUsed;
    }
    [StructLayout(LayoutKind.Sequential)]
    struct JOBOBJECT_BASIC_ACCOUNTING_INFORMATION {
        public long TotalUserTime;
        public long TotalKernelTime;
        public long ThisPeriodTotalUserTime;
        public long ThisPeriodTotalKernelTime;
        public uint TotalPageFaultCount;
        public uint TotalProcesses;
        public uint ActiveProcesses;
        public uint TotalTerminatedProcesses;
    }
    [DllImport("kernel32.dll", CharSet=CharSet.Unicode, SetLastError=true)]
    static extern IntPtr CreateJobObject(IntPtr lpJobAttributes, string lpName);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool SetInformationJobObject(IntPtr hJob, int infoClass, IntPtr info, uint len);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool AssignProcessToJobObject(IntPtr hJob, IntPtr hProcess);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool TerminateJobObject(IntPtr hJob, uint exitCode);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool QueryInformationJobObject(IntPtr hJob, int infoClass, IntPtr info, uint len, IntPtr returned);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool CloseHandle(IntPtr hObject);

    const int JobObjectBasicAccountingInformation = 1;
    const int JobObjectExtendedLimitInformation = 9;
    const uint JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE = 0x2000;

    public static IntPtr CreateKillOnClose(string name) {
        IntPtr job = CreateJobObject(IntPtr.Zero, name);
        if (job == IntPtr.Zero) { return IntPtr.Zero; }
        var info = new JOBOBJECT_EXTENDED_LIMIT_INFORMATION();
        info.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        int len = Marshal.SizeOf(typeof(JOBOBJECT_EXTENDED_LIMIT_INFORMATION));
        IntPtr ptr = Marshal.AllocHGlobal(len);
        try {
            Marshal.StructureToPtr(info, ptr, false);
            if (!SetInformationJobObject(job, JobObjectExtendedLimitInformation, ptr, (uint)len)) {
                CloseHandle(job);
                return IntPtr.Zero;
            }
        } finally { Marshal.FreeHGlobal(ptr); }
        return job;
    }
    public static bool Assign(IntPtr job, IntPtr process) {
        if (job == IntPtr.Zero || process == IntPtr.Zero) { return false; }
        return AssignProcessToJobObject(job, process);
    }
    public static int ActiveProcesses(IntPtr job) {
        if (job == IntPtr.Zero) { return -1; }
        var info = new JOBOBJECT_BASIC_ACCOUNTING_INFORMATION();
        int len = Marshal.SizeOf(typeof(JOBOBJECT_BASIC_ACCOUNTING_INFORMATION));
        IntPtr ptr = Marshal.AllocHGlobal(len);
        try {
            Marshal.StructureToPtr(info, ptr, false);
            if (!QueryInformationJobObject(job, JobObjectBasicAccountingInformation, ptr, (uint)len, IntPtr.Zero)) {
                return -1;
            }
            info = (JOBOBJECT_BASIC_ACCOUNTING_INFORMATION)Marshal.PtrToStructure(ptr, typeof(JOBOBJECT_BASIC_ACCOUNTING_INFORMATION));
            return (int)info.ActiveProcesses;
        } finally { Marshal.FreeHGlobal(ptr); }
    }
    public static bool Terminate(IntPtr job) {
        if (job == IntPtr.Zero) { return false; }
        return TerminateJobObject(job, 1);
    }
    public static void Close(IntPtr job) {
        if (job != IntPtr.Zero) { CloseHandle(job); }
    }
}
'@
    try {
        $null = Add-Type -TypeDefinition $code -Language CSharp -ErrorAction Stop
        $script:Hy4JobNativeReady = $true
        return $true
    } catch {
        $script:Hy4JobNativeError = [string]$_.Exception.Message
        return $false
    }
}

function New-Hy4JobHandle {
    param([string]$Name = '')
    if ([string]::IsNullOrEmpty($Name) -and -not [string]::IsNullOrEmpty($script:Hy4JobName)) { $Name = $script:Hy4JobName }
    $ready = Initialize-Hy4JobNative
    if (-not $ready) { return [IntPtr]::Zero }
    try { return [Hy4JobNative]::CreateKillOnClose($Name) } catch { return [IntPtr]::Zero }
}

# Terminate every process still in the job and poll the accounting until the
# job reports zero active processes. Ok is never optimistic.
function Stop-Hy4Job {
    param([IntPtr]$Job)
    if ($Job -eq [IntPtr]::Zero) {
        return [pscustomobject]@{ Ok=$false; Active=$null; Error='no job handle' }
    }
    $terminated = $false
    try { $terminated = [Hy4JobNative]::Terminate($Job) } catch { }
    $active = -1
    for ($i = 0; $i -lt 50; $i++) {
        try { $active = [Hy4JobNative]::ActiveProcesses($Job) } catch { $active = -1 }
        if ($active -eq 0) { break }
        Start-Sleep -Milliseconds 100
    }
    return [pscustomobject]@{
        Ok = ($active -eq 0); Active = $active; Terminated = $terminated
        Error = if ($active -eq 0) { '' } else { "job still reports $active active process(es) after terminate" }
    }
}

<#
.SYNOPSIS
Run a child with stdout/stderr redirected to files and capture its REAL exit
code on both Windows PowerShell 5.1 and PowerShell 7. Start-Process -PassThru is
not used: on PS 5.1 a hidden redirected child reports a null ExitCode.
#>
function Invoke-CapturedProcess {
    param(
        [Parameter(Mandatory=$true)][string]$FilePath,
        [string[]]$ArgumentList = @(),
        [Parameter(Mandatory=$true)][string]$WorkingDirectory,
        [Parameter(Mandatory=$true)][string]$StdOutPath,
        [Parameter(Mandatory=$true)][string]$StdErrPath,
        [int]$WallTimeoutSec = 90
    )
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $StdOutPath) | Out-Null
    # Create the job BEFORE the root starts. The root is a launcher that assigns
    # itself to this named job before it executes any target/user code, so there
    # is no start-to-assign window in which a child could escape.
    $jobTypeReady = Initialize-Hy4JobNative
    $jobName = 'Local\hy4-' + [guid]::NewGuid().ToString('N')
    $script:Hy4JobName = $jobName
    $job = [IntPtr]::Zero
    if ($jobTypeReady) { $job = New-Hy4JobHandle -Name $jobName }
    if ($job -eq [IntPtr]::Zero) {
        $err = 'job-unavailable: ' + [string]$script:Hy4JobNativeError
        [System.IO.File]::WriteAllText($StdOutPath, '')
        [System.IO.File]::WriteAllText($StdErrPath, $err)
        return [pscustomobject]@{
            Pid = $null; ExitCode = $null; ExitCodeSource = 'start-failed'; ExitConfirmed = $false
            TimedOut = $false; DrainTimedOut = $false; CleanupDone = $false
            CleanupScope = 'binding-failed'; CleanupError = $err; StartError = $err
            JobAssigned = $false; BindingError = $err
            WallMs = 0; StdOutPath = $StdOutPath; StdErrPath = $StdErrPath
        }
    }
    $launcher = Join-Path $PSScriptRoot 'fixtures/job-launcher.ps1'
    if (-not (Test-Path -LiteralPath $launcher)) {
        $err = "missing job launcher: $launcher"
        [Hy4JobNative]::Close($job)
        [System.IO.File]::WriteAllText($StdOutPath, '')
        [System.IO.File]::WriteAllText($StdErrPath, $err)
        return [pscustomobject]@{
            Pid = $null; ExitCode = $null; ExitCodeSource = 'start-failed'; ExitConfirmed = $false
            TimedOut = $false; DrainTimedOut = $false; CleanupDone = $false
            CleanupScope = 'binding-failed'; CleanupError = $err; StartError = $err
            JobAssigned = $false; BindingError = $err
            WallMs = 0; StdOutPath = $StdOutPath; StdErrPath = $StdErrPath
        }
    }
    $specPath = $StdOutPath + '.spec.json'
    $readyPath = $StdOutPath + '.jobready'
    # Fixture-only fault injection: make the launcher open a different name so
    # binding fails deterministically through the normal gate entry.
    $launcherJobName = $jobName
    if ($env:HY4_TEST_JOB_NAME_MISMATCH -eq '1') {
        $launcherJobName = 'Local\hy4-mismatch-' + [guid]::NewGuid().ToString('N')
    }
    Remove-Item -LiteralPath $readyPath -Force -ErrorAction SilentlyContinue
    $spec = [pscustomobject]@{ FilePath = $FilePath; Arguments = @($ArgumentList) }
    [System.IO.File]::WriteAllText($specPath, ($spec | ConvertTo-Json -Depth 4), (New-Object System.Text.UTF8Encoding($false)))
    $launcherArgs = @('-NoProfile','-ExecutionPolicy','Bypass','-File',$launcher,
        '-JobName',$launcherJobName,'-ReadyFile',$readyPath,'-SpecPath',$specPath)
    $argLine = (@($launcherArgs | ForEach-Object { ConvertTo-ProcessArgument ([string]$_) }) -join ' ')
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = (Get-Command powershell.exe -CommandType Application -ErrorAction Stop).Source
    $psi.Arguments = $argLine
    $psi.WorkingDirectory = $WorkingDirectory
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    try { $psi.StandardOutputEncoding = New-Object System.Text.UTF8Encoding($false) } catch { }
    try { $psi.StandardErrorEncoding = New-Object System.Text.UTF8Encoding($false) } catch { }

    $p = New-Object System.Diagnostics.Process
    $p.StartInfo = $psi
    $startError = ''
    try {
        if (-not $p.Start()) { throw 'Process.Start returned false' }
    } catch {
        $startError = [string]$_.Exception.Message
        try { [Hy4JobNative]::Close($job) } catch { }
        [System.IO.File]::WriteAllText($StdOutPath, '')
        [System.IO.File]::WriteAllText($StdErrPath, $startError)
        return [pscustomobject]@{
            Pid = $null; ExitCode = $null; ExitCodeSource = 'start-failed'; ExitConfirmed = $false
            TimedOut = $false; DrainTimedOut = $false; CleanupDone = $false
            CleanupScope = 'binding-failed'; CleanupError = $startError; StartError = $startError
            JobAssigned = $false; BindingError = $startError
            WallMs = 0; StdOutPath = $StdOutPath; StdErrPath = $StdErrPath
        }
    }

    $sw = [System.Diagnostics.Stopwatch]::StartNew()
    $processId = $p.Id
    $jobAssigned = $false
    $bindingError = ''
    $outTask = $p.StandardOutput.ReadToEndAsync()
    $errTask = $p.StandardError.ReadToEndAsync()
    $deadline = [DateTime]::UtcNow.AddSeconds($WallTimeoutSec)
    $exited = $false
    $timedOut = $false
    $drainTimedOut = $false
    $code = $null
    $codeSource = 'unconfirmed'
    $cleanupOk = $false
    $cleanupError = ''
    $cleanupScope = 'none'
    $activeAfter = $null
    $stop = $null

    $remaining = [int][Math]::Max(0, ($deadline - [DateTime]::UtcNow).TotalMilliseconds)
    try { $exited = $p.WaitForExit($remaining) } catch { $exited = $p.HasExited }
    if (-not $exited) {
        $timedOut = $true
        $code = 'KILLED_TIMEOUT'; $codeSource = 'timeout-kill'
        if ($job -ne [IntPtr]::Zero) { $stop = Stop-Hy4Job -Job $job }
        else { $stop = Stop-ProcessTree -ProcessId $processId }
        try { $null = $p.WaitForExit(10000) } catch { }
    } else {
        try { $p.WaitForExit(); $p.Refresh(); $code = $p.ExitCode } catch { $code = $null }
        if ($null -ne $code) { $codeSource = 'process' } else { $codeSource = 'unconfirmed' }
    }

    # The root is the launcher. It writes "ok" only after it has assigned itself
    # to the named job, before any target/user code runs. Missing/error marker
    # means binding failed and the gate must fail.
    $readyText = ''
    if (Test-Path -LiteralPath $readyPath) {
        try { $readyText = ([System.IO.File]::ReadAllText($readyPath)).Trim() } catch { $readyText = '' }
    }
    $jobAssigned = ($readyText -eq 'ok')
    if (-not $jobAssigned) {
        if ([string]::IsNullOrEmpty($readyText)) { $bindingError = 'job-ready-marker-missing' }
        else { $bindingError = $readyText }
        $cleanupError = $bindingError
    }

    # The root may exit while a descendant still holds the inherited stdout/stderr
    # pipe. The total wall budget covers output drain too: do not report success
    # just because the root exited early.
    $remaining = [int][Math]::Max(0, ($deadline - [DateTime]::UtcNow).TotalMilliseconds)
    $outDone = $false; $errDone = $false
    if ($remaining -gt 0) {
        $outDone = $outTask.Wait($remaining)
        $remaining = [int][Math]::Max(0, ($deadline - [DateTime]::UtcNow).TotalMilliseconds)
        if ($outDone -and $remaining -gt 0) { $errDone = $errTask.Wait($remaining) }
    } else {
        $outDone = $outTask.IsCompleted
        $errDone = $errTask.IsCompleted
    }
    if (-not ($outDone -and $errDone)) {
        $drainTimedOut = $true
        $timedOut = $true
        if ($job -ne [IntPtr]::Zero) {
            $stopDrain = Stop-Hy4Job -Job $job
            if (-not $stopDrain.Ok) { $cleanupError = $stopDrain.Error }
        } else {
            if (Get-Process -Id $processId -ErrorAction SilentlyContinue) {
                $stopDrain = Stop-ProcessTree -ProcessId $processId
                if (-not $stopDrain.Ok) { $cleanupError = $stopDrain.Error }
            }
        }
    }

    # Final cleanup: only a zero-active-process job is CleanupDone. A missing
    # binding marker is itself a failed stage even if no process remains.
    if ($jobAssigned) {
        try { $activeAfter = [Hy4JobNative]::ActiveProcesses($job) } catch { $activeAfter = -1 }
        if ($activeAfter -ne 0) {
            $finalStop = Stop-Hy4Job -Job $job
            $activeAfter = $finalStop.Active
            $cleanupOk = [bool]$finalStop.Ok
            if (-not $cleanupOk) { $cleanupError = $finalStop.Error }
        } else {
            $cleanupOk = $true
        }
        $cleanupScope = 'job'
        try { [Hy4JobNative]::Close($job) } catch { }
    } else {
        try { [Hy4JobNative]::Terminate($job) } catch { }
        try { [Hy4JobNative]::Close($job) } catch { }
        $cleanupOk = $false
        $cleanupScope = 'binding-failed'
        if ([string]::IsNullOrEmpty($cleanupError)) { $cleanupError = 'job binding failed' }
    }

    $out = Get-CapturedStreamText -Task $outTask -TimeoutMs 5000
    $err = Get-CapturedStreamText -Task $errTask -TimeoutMs 5000
    $utf8 = New-Object System.Text.UTF8Encoding($false)
    try { [System.IO.File]::WriteAllText($StdOutPath, $out, $utf8) } catch { }
    try { [System.IO.File]::WriteAllText($StdErrPath, $err, $utf8) } catch { }
    try { $p.Dispose() } catch { }
    return [pscustomobject]@{
        Pid = $processId
        ExitCode = $code
        ExitCodeSource = $codeSource
        ExitConfirmed = (($null -ne $code) -or $timedOut)
        TimedOut = $timedOut
        DrainTimedOut = $drainTimedOut
        CleanupDone = [bool]$cleanupOk
        CleanupScope = $cleanupScope
        CleanupError = [string]$cleanupError
        ActiveProcessesAfter = $activeAfter
        JobAssigned = [bool]$jobAssigned
        BindingError = [string]$bindingError
        StartError = $startError
        WallMs = [int64]$sw.ElapsedMilliseconds
        StdOutPath = $StdOutPath
        StdErrPath = $StdErrPath
    }
}

function Get-Sha256 {
    param([string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) { return $null }
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToUpperInvariant()
}

# Resolve git HEAD of a worktree; returns $null if not a git worktree.
function Get-TreeHead {
    param([string]$Tree)
    Push-Location -LiteralPath $Tree
    try {
        $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
        $v = & git rev-parse HEAD 2>$null
        $ec = $LASTEXITCODE
        $ErrorActionPreference = $old
        if ($ec -ne 0) { return $null }
        return ($v | Select-Object -First 1).Trim()
    } finally { Pop-Location }
}

<#
.SYNOPSIS
Resolve a commit label to a unique full 40-hex SHA via Git.
A full 40-hex input is accepted only if it names an existing commit; a short
input is resolved with `git rev-parse --verify <sha>^{commit}` so ambiguity or
a missing object is rejected instead of a loose substring comparison.
#>
function Resolve-CommitSha {
    param([string]$Tree, [string]$Sha)
    if ([string]::IsNullOrWhiteSpace($Sha)) { return [pscustomobject]@{ Ok=$false; Full=$null; Error='empty SHA' } }
    if ($Sha -notmatch '^[0-9a-fA-F]{4,40}$') {
        return [pscustomobject]@{ Ok=$false; Full=$null; Error='SHA is not 4-40 hex digits' }
    }
    Push-Location -LiteralPath $Tree
    try {
        $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
        # --verify with ^{commit} fails on ambiguity / missing / non-commit.
        $out = & git rev-parse --verify "$Sha^{commit}" 2>&1
        $ec = $LASTEXITCODE
        $ErrorActionPreference = $old
        if ($ec -ne 0) {
            return [pscustomobject]@{ Ok=$false; Full=$null; Error=(($out | Out-String).Trim()) }
        }
        $full = ($out | Select-Object -First 1).Trim()
        if ($full -notmatch '^[0-9a-fA-F]{40}$') {
            return [pscustomobject]@{ Ok=$false; Full=$null; Error="unexpected rev-parse result: $full" }
        }
        return [pscustomobject]@{ Ok=$true; Full=$full.ToLowerInvariant(); Error='' }
    } finally { Pop-Location }
}

function Test-TreeMatches {
    param([string]$Tree, [string]$ExpectedSha, [string]$ResolvedFull = '')
    $head = Get-TreeHead -Tree $Tree
    $resolved = if (-not [string]::IsNullOrEmpty($ResolvedFull)) { $ResolvedFull } else {
        (Resolve-CommitSha -Tree $Tree -Sha $ExpectedSha).Full
    }
    $headShort = if ($head -and $head.Length -ge 8) { $head.Substring(0,8) } else { '' }
    $ok = (-not [string]::IsNullOrEmpty($head) -and -not [string]::IsNullOrEmpty($resolved) -and $head -eq $resolved)
    return [pscustomobject]@{
        Head      = $head
        Expected  = $ExpectedSha
        Resolved  = $resolved
        Ok        = $ok
        ShortHead = $headShort
    }
}

# Collect environment fingerprint recorded on both sides.
function Get-EnvFingerprint {
    param([string]$Tree, [string]$Render, [string]$GoExe)
    $goVer = ''; $goArch = ''; $goOs = ''
    $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    try { $goVer = (& $GoExe version 2>$null | Select-Object -First 1) } catch {}
    try { $goArch = (& $GoExe env GOARCH 2>$null | Select-Object -First 1) } catch {}
    try { $goOs = (& $GoExe env GOOS 2>$null | Select-Object -First 1) } catch {}
    $ErrorActionPreference = $old
    $caption = ''
    $osVer = ''
    try {
        # Registry avoids the mojibake CIM captions can produce under PS 5.1.
        $cv = Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion' -ErrorAction Stop
        $caption = $cv.ProductName
        if ([string]::IsNullOrEmpty($caption)) { $caption = $cv.Caption }
        $osVer = [string]$cv.CurrentBuild
        if ([string]::IsNullOrEmpty($osVer)) { $osVer = [System.Environment]::OSVersion.VersionString }
    } catch { $osVer = [System.Environment]::OSVersion.VersionString }
    $psVer = $PSVersionTable.PSVersion.ToString()
    $proc = $env:NUMBER_OF_PROCESSORS
    $desktop = Get-DesktopCondition
    return [pscustomobject]@{
        GoExe       = $GoExe
        GoVersion   = $goVer
        GoArch      = $goArch
        GoOS        = $goOs
        OS          = $caption
        OSVersion   = $osVer
        PowerShell  = $psVer
        Processors  = $proc
        SessionName = $env:SESSIONNAME
        Render      = $Render
        Desktop     = $desktop
        CollectedAt = (Get-Date).ToString('o')
    }
}

# Heuristic desktop condition: session type + explorer presence + interactive DC.
function Get-DesktopCondition {
    $signals = @()
    $session = $env:SESSIONNAME
    $signals += "session=$session"
    $explorer = $false
    try { $explorer = [bool](Get-Process explorer -ErrorAction SilentlyContinue) } catch {}
    $signals += "explorer=$explorer"
    # Try to open the screen DC; a locked/headless session still has a DC, so
    # combine with explorer presence. Report 'unknown' when ambiguous.
    $state = 'available'
    if (-not $explorer -and ($session -like 'Service*' -or [string]::IsNullOrEmpty($session))) {
        $state = 'headless'
    } elseif (-not $explorer) {
        $state = 'no-shell'
    }
    return [pscustomobject]@{ State = $state; Signals = ($signals -join ',') }
}

# Parse go test -json lines into events (PSCustomObject[]).
function Read-JsonTestEvents {
    param([string]$LogPath)
    $events = @()
    if (-not (Test-Path -LiteralPath $LogPath)) { return $events }
    $lines = $null
    # A killed child may hold the handle briefly; retry a few times.
    for ($attempt = 0; $attempt -lt 6; $attempt++) {
        try { $lines = [System.IO.File]::ReadAllLines($LogPath); break }
        catch { Start-Sleep -Milliseconds 250 }
    }
    if ($null -eq $lines) { return $events }
    foreach ($line in $lines) {
        if ([string]::IsNullOrWhiteSpace($line)) { continue }
        try { $events += ($line | ConvertFrom-Json) } catch { }
    }
    return $events
}

# Map events to per-test final status. Terminal actions: pass/fail/skip.
# Returns an ordered hashtable test -> status.
function Get-TestStatuses {
    param([object[]]$Events)
    $map = @{}
    foreach ($e in $Events) {
        if (-not $e.PSObject.Properties['Test']) { continue }
        $t = [string]$e.Test
        if ([string]::IsNullOrEmpty($t)) { continue }
        if (-not $e.PSObject.Properties['Action']) { continue }
        $a = [string]$e.Action
        if ($a -eq 'pass')  { $map[$t] = 'pass' }
        if ($a -eq 'fail')  { $map[$t] = 'fail' }
        if ($a -eq 'skip')  { $map[$t] = 'skip' }
        if ($a -eq 'run' -and -not $map.ContainsKey($t)) { $map[$t] = 'running' }
    }
    return $map
}

# Detect build/infrastructure failure: stderr has build error and no Test events.
function Test-InfraFailure {
    param([string]$StdErrPath, [object[]]$Events)
    $hasTerminal = $false
    foreach ($e in $Events) {
        if ($e.PSObject.Properties['Action'] -and $e.Action -in @('pass','fail','skip')) { $hasTerminal = $true; break }
    }
    if ($hasTerminal) { return $false }
    if (Test-Path -LiteralPath $StdErrPath) {
        $txt = [System.IO.File]::ReadAllText($StdErrPath)
        if ($txt -match 'build failed|\[build failed\]|cannot find package|no required module|setup failed|^go: ') { return $true }
    }
    return $false
}

<#
.SYNOPSIS
Run one chunk of go tests in an isolated child with a hard timeout and
precise process-tree cleanup. Only the process this function starts is killed.
#>
function Invoke-TestChunk {
    param(
        [Parameter(Mandatory=$true)][string[]]$Names,
        [Parameter(Mandatory=$true)][string]$Tree,
        [Parameter(Mandatory=$true)][string]$LogPath,
        [string]$StdErrPath = '',
        [string]$GoExe = 'go',
        [string]$Package = './cmd/opstool',
        [int]$GoTestTimeoutSec = 60,
        [int]$WallTimeoutSec = 90,
        [string]$DataDir = '',
        [hashtable]$ExtraEnv = @{},
        [string]$RunnerScript = ''
    )
    if ($StdErrPath -eq '') { $StdErrPath = $LogPath + '.err' }
    $pattern = '^(' + (($Names | ForEach-Object { [regex]::Escape($_) }) -join '|') + ')$'

    Normalize-ProxyEnv
    # Resolve the real build cache / module paths BEFORE isolating application
    # data. Go derives GOCACHE from LocalAppData, so without this a data-dir
    # swap silently forces a full rebuild of every package.
    $resolvedGOCACHE = (& $GoExe env GOCACHE 2>$null | Select-Object -First 1).Trim()
    $resolvedGOPATH = (& $GoExe env GOPATH 2>$null | Select-Object -First 1).Trim()
    $savedGOCACHE = $env:GOCACHE
    $savedGOPATH = $env:GOPATH
    $savedLocal = $env:LocalAppData
    $savedApp = $env:APPDATA
    $env:GOTOOLCHAIN = 'local'
    if ($DataDir -ne '') {
        New-Item -ItemType Directory -Force -Path $DataDir | Out-Null
        $env:LocalAppData = $DataDir
        $env:APPDATA = $DataDir
    }
    if (-not [string]::IsNullOrEmpty($resolvedGOCACHE)) { $env:GOCACHE = $resolvedGOCACHE }
    if (-not [string]::IsNullOrEmpty($resolvedGOPATH)) { $env:GOPATH = $resolvedGOPATH }
    foreach ($k in $ExtraEnv.Keys) { Set-Item -Path "Env:$k" -Value ([string]$ExtraEnv[$k]) }
    # restore application env after the child exits (see end of function)
    $restoreEnv = $true

    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $LogPath) | Out-Null
    $goArgs = @('test','-json','-count=1','-timeout',"${GoTestTimeoutSec}s",'-run',$pattern,$Package)
    if ($RunnerScript -ne '') {
        # Deterministic fixture mode: run a local PowerShell fake-go with the
        # exact same argv contract. Used only by the tool's own regression.
        $exe = (Get-Command -Name 'powershell.exe' -ErrorAction Stop).Source
        $argv = @('-NoProfile','-ExecutionPolicy','Bypass','-File',$RunnerScript) + $goArgs
        $env:HY4_FIXTURE_EXIT_FILE = $LogPath + '.exitcode'
        Remove-Item -LiteralPath $env:HY4_FIXTURE_EXIT_FILE -Force -ErrorAction SilentlyContinue
    } else {
        $exe = $GoExe
        $argv = $goArgs
    }
    $capt = Invoke-CapturedProcess -FilePath $exe -ArgumentList $argv -WorkingDirectory $Tree `
        -StdOutPath $LogPath -StdErrPath $StdErrPath -WallTimeoutSec $WallTimeoutSec
    $startedPid = $capt.Pid
    $timedOut = $capt.TimedOut
    $code = $capt.ExitCode
    $codeSource = $capt.ExitCodeSource
    $cleanupDone = [bool]$capt.CleanupDone
    $cleanupError = [string]$capt.CleanupError
    $wallMs = [int64]$capt.WallMs
    $startError = [string]$capt.StartError
    # Fixture mode: a sidecar file is the authoritative exit code (the fixture
    # also exits with the same code; the sidecar proves the value deterministically).
    if ($RunnerScript -ne '' -and $env:HY4_FIXTURE_EXIT_FILE) {
        $ef = $env:HY4_FIXTURE_EXIT_FILE
        if (Test-Path -LiteralPath $ef) {
            $code = [int]([System.IO.File]::ReadAllText($ef)).Trim()
            $codeSource = 'fixture-sidecar'
        }
    }

    $events = Read-JsonTestEvents -LogPath $LogPath
    $statusMap = Get-TestStatuses -Events $events
    $infra = Test-InfraFailure -StdErrPath $StdErrPath -Events $events
    if ($startError -ne '') { $infra = $true }

    # Which tests actually emitted a `run` event? (vs never started at all)
    $ran = @{}
    $pkgPass = $false; $pkgFail = $false; $noTests = $false
    foreach ($e in $events) {
        if ($e.PSObject.Properties['Test'] -and $e.PSObject.Properties['Action'] -and $e.Action -eq 'run') {
            $ran[[string]$e.Test] = $true
        }
        if ($e.PSObject.Properties['Action'] -and -not $e.PSObject.Properties['Test']) {
            if ($e.Action -eq 'pass') { $pkgPass = $true }
            if ($e.Action -eq 'fail') { $pkgFail = $true }
        }
        if ($e.PSObject.Properties['Output'] -and [string]$e.Output -match 'no tests to run') { $noTests = $true }
    }
    # Effective exit code: the runner normally captures the real process code.
    # The package-event fallback exists only for genuinely unreadable codes and
    # is recorded with ExitConfirmed=false so it can never prove a pass.
    $codeEff = $code
    if ($null -eq $code -and -not $timedOut) {
        $codeSource = 'package-event'
        if ($pkgFail) { $codeEff = 1 } elseif ($pkgPass) { $codeEff = 0 } else { $codeEff = $null }
    }
    # Exit is "confirmed" only when a real process/sidecar code exists, or the
    # process was killed by our own timeout. A package terminal event is evidence
    # for classification, NOT proof of the process exit status: treating it as
    # proof would let a hidden/unreadable non-zero exit masquerade as a pass.
    $exitConfirmed = ($null -ne $code) -or $timedOut
    # Classify: terminal statuses win; otherwise decide by timeout/infra/exit.
    $classified = @{}
    foreach ($n in $Names) {
        if ($statusMap.ContainsKey($n) -and $statusMap[$n] -in @('pass','fail','skip')) {
            $classified[$n] = $statusMap[$n]
        } elseif ($infra) {
            $classified[$n] = 'infra'
        } elseif ($timedOut) {
            $classified[$n] = 'hang'
        } elseif ($ran.ContainsKey($n)) {
            # started but never reached a terminal action -> interrupted
            $classified[$n] = 'interrupted'
        } elseif ($noTests -or $codeEff -eq 0) {
            # never started and the package succeeded (e.g. no tests matched)
            $classified[$n] = 'not_run'
        } elseif ($codeEff -ne 0) {
            $classified[$n] = 'interrupted'
        } else {
            $classified[$n] = 'not_run'
        }
    }

    if ($restoreEnv) {
        $env:LocalAppData = $savedLocal
        $env:APPDATA = $savedApp
        if (-not [string]::IsNullOrEmpty($savedGOCACHE)) { $env:GOCACHE = $savedGOCACHE }
        if (-not [string]::IsNullOrEmpty($savedGOPATH)) { $env:GOPATH = $savedGOPATH }
        if ($RunnerScript -ne '') { Remove-Item 'Env:HY4_FIXTURE_EXIT_FILE' -ErrorAction SilentlyContinue }
    }

    return [pscustomobject]@{
        Names         = $Names
        Pattern       = $pattern
        Pid           = $startedPid
        ExitCode      = $codeEff
        ExitCodeSource = $codeSource
        ExitConfirmed = $exitConfirmed
        PackageFail   = $pkgFail
        PackagePass   = $pkgPass
        TimedOut      = $timedOut
        Infra         = $infra
        LogPath       = $LogPath
        StdErrPath    = $StdErrPath
        Status        = $classified
        WallMs        = $wallMs
        CleanupDone   = $cleanupDone
        CleanupScope  = [string]$capt.CleanupScope
        CleanupError  = $cleanupError
        ActiveProcessesAfter = $capt.ActiveProcessesAfter
        JobAssigned   = [bool]$capt.JobAssigned
        BindingError  = [string]$capt.BindingError
        DrainTimedOut = [bool]$capt.DrainTimedOut
        StartError    = $startError
    }
}

# Split a name list into fixed-size chunks.
function Split-IntoChunks {
    param([string[]]$Names, [int]$Size = 40)
    $chunks = New-Object 'System.Collections.Generic.List[object]'
    for ($i = 0; $i -lt $Names.Count; $i += $Size) {
        $end = [Math]::Min($i + $Size, $Names.Count) - 1
        $slice = @($Names[$i..$end])
        $chunks.Add($slice)
    }
    # -NoEnumerate keeps the outer chunk array intact across the pipeline.
    Write-Output -NoEnumerate $chunks.ToArray()
}

<#
.SYNOPSIS
Run `go test -json ./internal/...` (Core layer) in an isolated child with the
same hard timeout + process-tree cleanup as Invoke-TestChunk.
#>
function Invoke-InternalTests {
    param(
        [Parameter(Mandatory=$true)][string]$Tree,
        [Parameter(Mandatory=$true)][string]$LogPath,
        [string]$StdErrPath = '',
        [string]$GoExe = 'go',
        [int]$GoTestTimeoutSec = 120,
        [int]$WallTimeoutSec = 180,
        [string]$DataDir = ''
    )
    if ($StdErrPath -eq '') { $StdErrPath = $LogPath + '.err' }
    Normalize-ProxyEnv
    $resolvedGOCACHE = (& $GoExe env GOCACHE 2>$null | Select-Object -First 1).Trim()
    $resolvedGOPATH = (& $GoExe env GOPATH 2>$null | Select-Object -First 1).Trim()
    $savedLocal = $env:LocalAppData; $savedApp = $env:APPDATA
    $env:GOTOOLCHAIN = 'local'
    if ($DataDir -ne '') {
        New-Item -ItemType Directory -Force -Path $DataDir | Out-Null
        $env:LocalAppData = $DataDir; $env:APPDATA = $DataDir
    }
    if ($resolvedGOCACHE) { $env:GOCACHE = $resolvedGOCACHE }
    if ($resolvedGOPATH) { $env:GOPATH = $resolvedGOPATH }
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $LogPath) | Out-Null
    $argv = @('test','-json','-count=1','-timeout',"${GoTestTimeoutSec}s",'./internal/...')
    $capt = Invoke-CapturedProcess -FilePath $GoExe -ArgumentList $argv -WorkingDirectory $Tree `
        -StdOutPath $LogPath -StdErrPath $StdErrPath -WallTimeoutSec $WallTimeoutSec
    $pid0 = $capt.Pid; $timedOut = $capt.TimedOut; $code = $capt.ExitCode
    $events = Read-JsonTestEvents -LogPath $LogPath
    $byPkg = @{}
    foreach ($e in $events) {
        if (-not $e.PSObject.Properties['Action']) { continue }
        $a = [string]$e.Action
        if ($a -notin @('pass','fail','skip')) { continue }
        $pkg = if ($e.PSObject.Properties['Package']) { [string]$e.Package } else { '' }
        if (-not $pkg) { continue }
        if (-not $byPkg.ContainsKey($pkg)) { $byPkg[$pkg] = @{ pass=0; fail=0; skip=0 } }
        $byPkg[$pkg][$a]++
    }
    $env:LocalAppData = $savedLocal; $env:APPDATA = $savedApp
    if ($resolvedGOCACHE) { $env:GOCACHE = $resolvedGOCACHE }
    return [pscustomobject]@{
        Pid=$pid0; ExitCode=$code; ExitCodeSource=$capt.ExitCodeSource
        ExitConfirmed=(($null -ne $code) -or $timedOut)
        TimedOut=$timedOut; LogPath=$LogPath; WallMs=$capt.WallMs;
        StdErrPath=$StdErrPath; ByPackage=$byPkg;
        CleanupDone=[bool]$capt.CleanupDone; CleanupScope=[string]$capt.CleanupScope
        ActiveProcessesAfter=$capt.ActiveProcessesAfter; JobAssigned=[bool]$capt.JobAssigned
        DrainTimedOut=[bool]$capt.DrainTimedOut; CleanupError=[string]$capt.CleanupError
        StartError=[string]$capt.StartError
    }
}

<#
.SYNOPSIS
Run `go vet` on a worktree in an isolated child; capture exit code + raw log.
#>
function Invoke-GoVet {
    param(
        [Parameter(Mandatory=$true)][string]$Tree,
        [Parameter(Mandatory=$true)][string]$LogPath,
        [string]$GoExe = 'go',
        [int]$WallTimeoutSec = 120
    )
    Normalize-ProxyEnv
    $resolvedGOCACHE = (& $GoExe env GOCACHE 2>$null | Select-Object -First 1).Trim()
    if ($resolvedGOCACHE) { $env:GOCACHE = $resolvedGOCACHE }
    $env:GOTOOLCHAIN = 'local'
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $LogPath) | Out-Null
    $argv = @('vet','./cmd/opstool','./internal/...')
    $capt = Invoke-CapturedProcess -FilePath $GoExe -ArgumentList $argv -WorkingDirectory $Tree `
        -StdOutPath $LogPath -StdErrPath ($LogPath + '.err') -WallTimeoutSec $WallTimeoutSec
    return [pscustomobject]@{
        Pid=$capt.Pid; ExitCode=$capt.ExitCode; ExitCodeSource=$capt.ExitCodeSource
        ExitConfirmed=($null -ne $capt.ExitCode -or $capt.TimedOut)
        TimedOut=$capt.TimedOut; LogPath=$LogPath; WallMs=$capt.WallMs;
        CleanupDone=[bool]$capt.CleanupDone; CleanupScope=[string]$capt.CleanupScope
        ActiveProcessesAfter=$capt.ActiveProcessesAfter; JobAssigned=[bool]$capt.JobAssigned
        DrainTimedOut=[bool]$capt.DrainTimedOut; CleanupError=[string]$capt.CleanupError
        StartError=[string]$capt.StartError
    }
}

# Reconcile two status maps into the required report groups.
function New-ReconcileReport {
    param(
        [hashtable]$Candidate,
        [hashtable]$Baseline,
        [string[]]$AllTests,
        [hashtable]$RerunStatus = @{}
    )
    $bothFail   = @(); $bothHang  = @(); $bothBad = @()
    $candOnly   = @(); $baseOnly  = @(); $notRun = @(); $unstable = @()
    # "not_run" is NOT an executed failure: a test absent on one side must not
    # be reported as a common failure. Only real executed-bad states compare.
    $actualBad  = @('fail','hang','interrupted','infra')
    foreach ($t in $AllTests) {
        $c = if ($Candidate.ContainsKey($t)) { $Candidate[$t] } else { 'not_run' }
        $b = if ($Baseline.ContainsKey($t)) { $Baseline[$t] } else { 'not_run' }
        if ($c -in $actualBad -and $b -in $actualBad) {
            if ($c -eq 'fail' -and $b -eq 'fail') { $bothFail += $t }
            elseif ($c -eq 'hang' -and $b -eq 'hang') { $bothHang += $t }
            else { $bothBad += $t }
        } elseif ($c -in $actualBad) {
            # candidate fails while baseline is pass/skip/not_run -> candidate-only
            $candOnly += $t
        } elseif ($b -in $actualBad) {
            $baseOnly += $t
        }
        if ($c -eq 'not_run' -or $b -eq 'not_run') { $notRun += $t }
        # Unstable is evidence-backed: only populated when a rerun was actually
        # executed (RerunStatus has the test) and disagreed with the first run.
        if ($RerunStatus.ContainsKey($t) -and $c -ne $RerunStatus[$t]) { $unstable += $t }
    }
    return [pscustomobject]@{
        CommonFailures   = @($bothFail | Sort-Object)
        CommonHangs      = @($bothHang | Sort-Object)
        CommonOtherBad   = @($bothBad | Sort-Object)
        CandidateOnly    = @($candOnly | Sort-Object)
        BaselineOnly     = @($baseOnly | Sort-Object)
        NotRun           = @($notRun | Sort-Object)
        Unstable         = @($unstable | Sort-Object)
        CandidateBadCount = @($candOnly).Count
    }
}

function Get-PeMachine {
    param([string]$Path)
    $fs = [System.IO.File]::OpenRead($Path)
    try {
        $br = New-Object System.IO.BinaryReader($fs)
        $fs.Position = 0
        if ($br.ReadUInt16() -ne 0x5A4D) { return 'NOT_PE' }
        $fs.Position = 0x3C
        $peOff = $br.ReadUInt32()
        $fs.Position = $peOff
        if ($br.ReadUInt32() -ne 0x00004550) { return 'BAD_PE_SIG' }
        return ('0x{0:X4}' -f $br.ReadUInt16())   # 0x8664=amd64, 0x014c=386
    } finally { $fs.Dispose() }
}

<#
.SYNOPSIS
Reusable build acceptance: run scripts/build.ps1, verify both PE artifacts,
hash them and run -smoke -render gdi. Returns a structured result; NEVER exits,
so the main gate can decide the final exit code. No pre-existing artifact can
be counted as a fresh build.
#>
function Invoke-BuildAcceptance {
    param(
        [Parameter(Mandatory=$true)][string]$Tree,
        [Parameter(Mandatory=$true)][string]$ExpectedSha,
        [Parameter(Mandatory=$true)][string]$OutputDir,
        [string]$GoExe = 'go',
        [int]$SmokeTimeoutSec = 30,
        [switch]$Win7,
        [string]$GoExeWin7 = ''
    )
    Normalize-ProxyEnv
    $env:GOTOOLCHAIN = 'local'
    New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
    $buildLog = Join-Path $OutputDir 'build.log'
    $distDir = if ($Win7) { Join-Path $Tree 'dist/win7' } else { Join-Path $Tree 'dist' }
    $product = if ($Win7) { 'OpsTool-Win7' } else { 'OpsTool-Demo' }

    # Snapshot pre-existing artifacts before compiling.
    $preExisting = @{}
    foreach ($suffix in @('x64','x86')) {
        $f = Join-Path $distDir "$product-$suffix.exe"
        if (Test-Path -LiteralPath $f) {
            $it = Get-Item -LiteralPath $f
            $preExisting[$suffix] = [pscustomobject]@{
                Path=$f; Length=$it.Length; SHA256=(Get-Sha256 $f); LastWriteUtc=$it.LastWriteTimeUtc.ToString('o')
            }
        }
    }
    $resolvedGo = (Get-Command -Name $GoExe -CommandType Application -ErrorAction Stop).Source
    $shaCheck = Test-TreeMatches -Tree $Tree -ExpectedSha $ExpectedSha
    if (-not $shaCheck.Ok) {
        return [pscustomobject]@{ Pass=$false; Bad=1; StageError="HEAD $($shaCheck.Head) != $ExpectedSha";
            BuildExit=$null; Artifacts=@(); Smoke=@(); ManifestPath=$null }
    }
    $buildScript = Join-Path $Tree 'scripts/build.ps1'
    if (-not (Test-Path -LiteralPath $buildScript)) {
        return [pscustomobject]@{ Pass=$false; Bad=1; StageError="missing build script: $buildScript";
            BuildExit=$null; Artifacts=@(); Smoke=@(); ManifestPath=$null }
    }
    $buildArgs = @('-GoExe',$resolvedGo,'-Arch','all')
    $buildParams = @{ GoExe = $resolvedGo; Arch = 'all' }
    if ($Win7) {
        if ([string]::IsNullOrEmpty($GoExeWin7)) {
            return [pscustomobject]@{ Pass=$false; Bad=1; StageError='-Win7 requires -GoExeWin7';
                BuildExit=$null; Artifacts=@(); Smoke=@(); ManifestPath=$null }
        }
        # Hashtable splatting is required for named parameters; an array splat
        # would pass "-Win7" positionally and silently run the normal build.
        $buildParams['Win7'] = $true
        $buildParams['GoExe'] = $GoExeWin7
        $buildArgs += @('-Win7','-GoExe',$GoExeWin7)
    }
    Write-Hy4 "build start: $buildScript (GoExe=$($buildParams['GoExe']) Win7=$([bool]$Win7))"
    $buildStart = [DateTime]::UtcNow
    $oldEap = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    # build.ps1 is itself a PowerShell script: its `exit N` updates the GLOBAL
    # LASTEXITCODE. Assigning a function-local $LASTEXITCODE here would shadow
    # it and make a failing build look like exit 0.
    $global:LASTEXITCODE = 0
    $out = & $buildScript @buildParams 2>&1
    $buildExit = $global:LASTEXITCODE
    $ErrorActionPreference = $oldEap
    $buildLines = @()
    if ($null -ne $out) { $buildLines = @($out | ForEach-Object { [string]$_ }) }
    [System.IO.File]::WriteAllLines($buildLog, [string[]]$buildLines)
    $buildEnd = [DateTime]::UtcNow
    Write-Hy4 "build exit=$buildExit"

    $artifacts = @(); $smoke = @()
    foreach ($suffix in @('x64','x86')) {
        $f = Join-Path $distDir "$product-$suffix.exe"
        if (-not (Test-Path -LiteralPath $f)) {
            $artifacts += [pscustomobject]@{ Arch=$suffix; Path=$f; Fresh=$false; Error='missing'; SHA256=$null; Machine=$null }
            continue
        }
        $it = Get-Item -LiteralPath $f
        $fresh = $it.LastWriteTimeUtc -ge $buildStart.AddSeconds(-2)
        if ($preExisting.ContainsKey($suffix)) {
            $old = $preExisting[$suffix]
            $fresh = $fresh -and ($it.LastWriteTimeUtc -ne [DateTime]::Parse($old.LastWriteUtc))
        }
        $machine = Get-PeMachine -Path $f
        $sha = Get-Sha256 -Path $f
        $expected = if ($suffix -eq 'x64') { '0x8664' } else { '0x014C' }
        $artifacts += [pscustomobject]@{
            Arch=$suffix; Path=$f; Fresh=$fresh; Machine=$machine; ExpectedMachine=$expected
            Length=$it.Length; SHA256=$sha; LastWriteUtc=$it.LastWriteTimeUtc.ToString('o')
            PreExistingSHA256=$(if ($preExisting.ContainsKey($suffix)) { $preExisting[$suffix].SHA256 } else { $null })
        }
        $smokeLog = Join-Path $OutputDir "smoke-$suffix.log"
        $capt = Invoke-CapturedProcess -FilePath $f -ArgumentList @('-smoke','-render','gdi') `
            -WorkingDirectory $Tree -StdOutPath $smokeLog -StdErrPath ($smokeLog + '.err') -WallTimeoutSec $SmokeTimeoutSec
        $pid0 = $capt.Pid; $to = $capt.TimedOut; $scode = $capt.ExitCode
        $sout = ''
        if (Test-Path $smokeLog) { $sout = (Get-Content $smokeLog -Raw -ErrorAction SilentlyContinue).Trim() }
        $smoke += [pscustomobject]@{ Arch=$suffix; Pid=$pid0; ExitCode=$scode; ExitCodeSource=$capt.ExitCodeSource;
            ExitConfirmed=[bool]$capt.ExitConfirmed; CleanupDone=[bool]$capt.CleanupDone;
            TimedOut=$to; Log=$smokeLog; Output=$sout }
        Write-Hy4 "smoke $suffix exit=$scode source=$($capt.ExitCodeSource) confirmed=$($capt.ExitConfirmed) timeout=$to"
    }

    $goVer = (& $GoExe version 2>$null | Select-Object -First 1)
    $manifest = [pscustomobject]@{
        Tool='hy4-build-acceptance'; Version=$script:HY4_VERSION; GeneratedAt=(Get-Date).ToString('o')
        SourceSHA=$shaCheck.Head; ExpectedSha=$ExpectedSha; ResolvedSha=$shaCheck.Resolved; Tree=$Tree
        BuildScript='scripts/build.ps1'; BuildArgs=($buildArgs -join ' ')
        GoExe=$resolvedGo; GoVersion=$goVer; Win7=[bool]$Win7
        BuildStartUtc=$buildStart.ToString('o'); BuildEndUtc=$buildEnd.ToString('o'); BuildExit=$buildExit
        PreExisting=$preExisting; Artifacts=@($artifacts); Smoke=@($smoke)
    }
    $manifestPath = Join-Path $OutputDir 'build-manifest.json'
    [System.IO.File]::WriteAllText($manifestPath, ($manifest | ConvertTo-Json -Depth 10))

    $bad = 0
    foreach ($a in $artifacts) {
        if (-not $a.Fresh -or $a.Machine -ne $a.ExpectedMachine -or -not $a.SHA256) { $bad++ }
    }
    foreach ($s in $smoke) {
        if ($s.TimedOut -or $s.ExitCode -ne 0 -or -not $s.ExitConfirmed -or -not $s.CleanupDone) { $bad++ }
    }
    if ($buildExit -ne 0) { $bad++ }
    Write-Hy4 "build-acceptance bad=$bad artifacts=$($artifacts.Count) smoke=$($smoke.Count)"
    return [pscustomobject]@{
        Pass=($bad -eq 0); Bad=$bad; BuildExit=$buildExit; Manifest=$manifest
        ManifestPath=$manifestPath; Artifacts=@($artifacts); Smoke=@($smoke); StageError=''
    }
}

# dot-source compatible: functions/variables are intentionally global to caller.
