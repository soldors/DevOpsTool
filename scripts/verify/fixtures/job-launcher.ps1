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

# Quote one argument using the Windows CommandLineToArgvW rules. The launcher
# must not hand the vector to PowerShell's native-argument re-quoting ("& $exe
# @argList"): that silently drops empty strings, strips embedded quotes and
# breaks the quoting around trailing backslashes. Building the command line
# here keeps every argument byte-for-byte intact for the target.
function ConvertTo-NativeArgument {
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

$bindCode = @'
using System;
using System.Runtime.InteropServices;
public static class Hy4JobBind {
    [StructLayout(LayoutKind.Sequential, CharSet=CharSet.Unicode)]
    struct STARTUPINFO {
        public uint cb;
        public string lpReserved;
        public string lpDesktop;
        public string lpTitle;
        public uint dwX;
        public uint dwY;
        public uint dwXSize;
        public uint dwYSize;
        public uint dwXCountChars;
        public uint dwYCountChars;
        public uint dwFillAttribute;
        public uint dwFlags;
        public ushort wShowWindow;
        public ushort cbReserved2;
        public IntPtr lpReserved2;
        public IntPtr hStdInput;
        public IntPtr hStdOutput;
        public IntPtr hStdError;
    }
    [StructLayout(LayoutKind.Sequential)]
    struct PROCESS_INFORMATION {
        public IntPtr hProcess;
        public IntPtr hThread;
        public uint dwProcessId;
        public uint dwThreadId;
    }
    [DllImport("kernel32.dll", CharSet=CharSet.Unicode, SetLastError=true)]
    static extern IntPtr OpenJobObject(uint desiredAccess, bool inheritHandle, string name);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool AssignProcessToJobObject(IntPtr job, IntPtr process);
    [DllImport("kernel32.dll")]
    static extern IntPtr GetCurrentProcess();
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool CloseHandle(IntPtr handle);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern IntPtr GetStdHandle(int nStdHandle);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool DuplicateHandle(IntPtr sourceProcess, IntPtr sourceHandle,
        IntPtr targetProcess, out IntPtr targetHandle, uint desiredAccess, bool inheritHandle, uint options);
    [DllImport("kernel32.dll", CharSet=CharSet.Unicode, SetLastError=true)]
    static extern bool CreateProcess(string applicationName, System.Text.StringBuilder commandLine,
        IntPtr processAttributes, IntPtr threadAttributes, bool inheritHandles, uint creationFlags,
        IntPtr environment, string currentDirectory, ref STARTUPINFO startupInfo, out PROCESS_INFORMATION processInformation);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern uint WaitForSingleObject(IntPtr handle, uint milliseconds);
    [DllImport("kernel32.dll", SetLastError=true)]
    static extern bool GetExitCodeProcess(IntPtr process, out uint exitCode);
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
    static IntPtr DuplicateInheritable(IntPtr handle) {
        if (handle == IntPtr.Zero || handle == new IntPtr(-1)) { return IntPtr.Zero; }
        IntPtr copy;
        if (!DuplicateHandle(GetCurrentProcess(), handle, GetCurrentProcess(), out copy, 0, true, 0x00000002)) {
            return IntPtr.Zero;
        }
        return copy;
    }
    // Spawn the target as a direct child that inherits the launcher's already
    // redirected stdin/stdout/stderr handles. Waiting on the process handle
    // returns as soon as the target exits (unlike Start-Process -Wait, which
    // also waits for descendants and would hide the drain/cleanup window from
    // the caller). Returns the target's real exit code.
    public static int Spawn(string application, string commandLine, string currentDirectory) {
        IntPtr stdin = IntPtr.Zero, stdout = IntPtr.Zero, stderr = IntPtr.Zero;
        try {
            stdin = DuplicateInheritable(GetStdHandle(-10));
            stdout = DuplicateInheritable(GetStdHandle(-11));
            stderr = DuplicateInheritable(GetStdHandle(-12));
            STARTUPINFO si = new STARTUPINFO();
            si.cb = (uint)Marshal.SizeOf(typeof(STARTUPINFO));
            si.dwFlags = 0x00000100; // STARTF_USESTDHANDLES
            si.hStdInput = stdin;
            si.hStdOutput = stdout;
            si.hStdError = stderr;
            PROCESS_INFORMATION pi = new PROCESS_INFORMATION();
            System.Text.StringBuilder line = new System.Text.StringBuilder(commandLine);
            // CREATE_NO_WINDOW: the launcher has no console; do not create one.
            if (!CreateProcess(application, line, IntPtr.Zero, IntPtr.Zero, true, 0x08000000,
                    IntPtr.Zero, currentDirectory, ref si, out pi)) {
                throw new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error(),
                    "CreateProcess failed: " + application);
            }
            try {
                uint wait = WaitForSingleObject(pi.hProcess, 0xFFFFFFFF);
                if (wait == 0xFFFFFFFF) {
                    throw new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error(),
                        "WaitForSingleObject failed: " + application);
                }
                uint code;
                if (!GetExitCodeProcess(pi.hProcess, out code)) {
                    throw new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error(),
                        "GetExitCodeProcess failed: " + application);
                }
                return unchecked((int)code);
            } finally {
                CloseHandle(pi.hThread);
                CloseHandle(pi.hProcess);
            }
        } finally {
            if (stdin != IntPtr.Zero) { CloseHandle(stdin); }
            if (stdout != IntPtr.Zero) { CloseHandle(stdout); }
            if (stderr != IntPtr.Zero) { CloseHandle(stderr); }
        }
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
    $argLine = ''
    if ($argList.Count -gt 0) {
        $argLine = (@($argList | ForEach-Object { ConvertTo-NativeArgument ([string]$_) }) -join ' ')
    }

    # Start the target only after the self-assign above. Spawn creates the
    # child with the launcher's own redirected std handles, so the caller reads
    # the target's bytes directly and a descendant that keeps the pipe open is
    # still visible to the caller's drain accounting. The argument line is
    # pre-quoted with CommandLineToArgvW rules, so the vector is preserved
    # exactly (empty strings, embedded quotes, spaces, trailing backslashes).
    $cwd = (Get-Location).ProviderPath
    # CreateProcess does not search PATH for an application name; resolve bare
    # executable names (e.g. "go") the same way the previous call operator did.
    if (-not [System.IO.Path]::IsPathRooted($exe) -and $exe -notmatch '[\\/]') {
        $resolvedExe = (Get-Command -Name $exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1)
        if ($null -eq $resolvedExe) { throw "executable not found on PATH: $exe" }
        $exe = [string]$resolvedExe.Source
    }
    $cmdLine = ConvertTo-NativeArgument $exe
    if ($argLine -ne '') { $cmdLine = $cmdLine + ' ' + $argLine }
    $code = [Hy4JobBind]::Spawn($exe, $cmdLine, $cwd)
    [Hy4JobBind]::Close($job)
    exit ([int]$code)
} catch {
    Write-Ready ('error:launch:' + $_.Exception.Message)
    [Hy4JobBind]::Close($job)
    exit 72
}
