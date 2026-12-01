<#
Argument-fidelity regression for the HY4 job launcher.

The launcher is the root process of every captured run. It must bind itself to
the caller's named job BEFORE it starts the target, and it must hand the exact
argument vector to that target. PowerShell's native-argument re-quoting is
lossy for empty strings, embedded double quotes, spaces and trailing
backslashes, so the launcher builds the Windows command line itself and
forwards stdout/stderr byte-for-byte.

Each case below runs a real native fixture (fixtures/args-echo) through the
normal Invoke-CapturedProcess entry and asserts, per case:
  - every argument round-trips exactly (ordinal comparison, order preserved)
  - stdout carries exactly one ARGS-ECHO line and no extra text
  - stderr carries exactly the fixture marker
  - the exit code is the real process exit code requested by the fixture
  - the job was bound before the target ran and cleanup reached zero processes

Exit code: 0 only when every case passes.
#>
[CmdletBinding()]
param(
    [string]$OutputDir = (Join-Path $PSScriptRoot '../../../.cache/hy4-args-regression'),
    [string]$GoExe = 'go',
    [string]$FixtureExe = '',
    [int]$WallTimeoutSec = 30
)
$ErrorActionPreference = 'Continue'
. (Join-Path $PSScriptRoot 'lib.ps1')

$fixtureDir = Join-Path $PSScriptRoot 'fixtures/args-echo'
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
$tree = Split-Path -Parent $PSScriptRoot

$script:results = @()
function Check {
    param([string]$Case, [string]$Name, [bool]$Ok, [string]$Detail)
    $script:results += [pscustomobject]@{ Case=$Case; Check=$Name; Pass=$Ok; Detail=$Detail }
    $tag = if ($Ok) { 'PASS' } else { 'FAIL' }
    Write-Output ("[{0}] {1}/{2}: {3}" -f $tag, $Case, $Name, $Detail)
}

function Compare-ArgVector {
    param([string[]]$Expected, [object[]]$Actual)
    if ($null -eq $Actual) { $Actual = @() }
    if ($Expected.Count -ne $Actual.Count) { return "count expected=$($Expected.Count) actual=$($Actual.Count)" }
    for ($i = 0; $i -lt $Expected.Count; $i++) {
        $a = [string]$Actual[$i]
        if ($Expected[$i] -cne $a) { return "arg[$i] expected=<${($Expected[$i])}> actual=<$a>" }
    }
    return ''
}

$exe = $FixtureExe
$buildLog = Join-Path $OutputDir 'fixture-build.log'
if ([string]::IsNullOrEmpty($exe)) {
    $exe = Join-Path $OutputDir 'args-echo.exe'
    Push-Location -LiteralPath $fixtureDir
    try {
        $buildOut = (& $GoExe build -o $exe . 2>&1 | Out-String)
        $buildExit = $LASTEXITCODE
    } finally { Pop-Location }
    [System.IO.File]::WriteAllText($buildLog, $buildOut)
    if ($buildExit -ne 0 -or -not (Test-Path -LiteralPath $exe)) {
        Write-Output ("[FAIL] fixture-build: exit=$buildExit exe=$exe")
        Write-Output $buildOut
        exit 1
    }
    Write-Output ("[PASS] fixture-build: exit=0 exe=$exe")
}

# --- cases -----------------------------------------------------------------
# Empty strings, embedded quotes, runs of spaces/tabs and trailing
# backslashes are the four lossy categories, plus a combined case and the
# no-argument case.
$cases = @(
    [pscustomobject]@{
        Name = 'no-args'
        Args = @()
        Exit = 0
    },
    [pscustomobject]@{
        Name = 'empty-args'
        Args = @('', '', '--exit-code', '0', '')
        Exit = 0
    },
    [pscustomobject]@{
        Name = 'embedded-quotes'
        Args = @('a"b', '"lead', 'trail"', '""', 'a"b"c', '--exit-code', '0')
        Exit = 0
    },
    [pscustomobject]@{
        Name = 'spaces'
        Args = @('hello world', ' lead', 'trail ', 'two  spaces', "tab`tinside", '--exit-code', '0')
        Exit = 0
    },
    [pscustomobject]@{
        Name = 'trailing-backslash'
        Args = @('C:\temp\', 'C:\Program Files\', '\\server\share\', 'ends\\', '--exit-code', '0')
        Exit = 0
    },
    [pscustomobject]@{
        Name = 'combined'
        Args = @('', 'has space and "quote"', 'C:\path with space\', '\', '"', '--exit-code', '42')
        Exit = 42
    }
)

$index = 0
foreach ($case in $cases) {
    $index++
    $name = [string]$case.Name
    $tag = '{0:d2}-{1}' -f $index, $name
    $stdoutPath = Join-Path $OutputDir ("$tag.out.log")
    $stderrPath = Join-Path $OutputDir ("$tag.err.log")
    $expectedArgs = @($case.Args)
    $capt = Invoke-CapturedProcess -FilePath $exe -ArgumentList $expectedArgs -WorkingDirectory $tree `
        -StdOutPath $stdoutPath -StdErrPath $stderrPath -WallTimeoutSec $WallTimeoutSec

    $stdout = ''
    $stderr = ''
    if (Test-Path -LiteralPath $stdoutPath) { $stdout = [System.IO.File]::ReadAllText($stdoutPath) }
    if (Test-Path -LiteralPath $stderrPath) { $stderr = [System.IO.File]::ReadAllText($stderrPath) }

    Check $name 'job-assigned' ([bool]$capt.JobAssigned) ("assigned=$($capt.JobAssigned) binding=$($capt.BindingError)")
    Check $name 'cleanup-done' ([bool]$capt.CleanupDone -and -not [bool]$capt.TimedOut) `
        ("cleanup=$($capt.CleanupDone)/$($capt.CleanupScope) timeout=$($capt.TimedOut) drain=$($capt.DrainTimedOut) active=$($capt.ActiveProcessesAfter) err=$($capt.CleanupError)")

    $expectedExit = [int]$case.Exit
    Check $name 'exit-code' (($capt.ExitCode -eq $expectedExit) -and ($capt.ExitCodeSource -eq 'process')) `
        ("expected=$expectedExit actual=$($capt.ExitCode) source=$($capt.ExitCodeSource) confirmed=$($capt.ExitConfirmed)")

    $lines = @($stdout -split "`r?`n" | Where-Object { $_ -ne '' })
    $payload = $null
    $parseError = ''
    if ($lines.Count -ne 1 -or -not ($lines[0] -like 'ARGS-ECHO *')) {
        $parseError = "stdout lines=$($lines.Count) first=<$(@($lines)[0])>"
    } else {
        try { $payload = ($lines[0].Substring('ARGS-ECHO '.Length)) | ConvertFrom-Json } catch { $parseError = "json: $($_.Exception.Message)" }
    }
    if ($null -eq $payload) {
        Check $name 'stdout-shape' $false $parseError
        Check $name 'argv' $false 'no payload'
    } else {
        Check $name 'stdout-shape' $true 'single ARGS-ECHO line'
        $argvDiff = Compare-ArgVector -Expected $expectedArgs -Actual @($payload.argv)
        $argvDetail = if ($argvDiff -eq '') { "count=$($expectedArgs.Count)" } else { $argvDiff }
        Check $name 'argv' ($argvDiff -eq '') $argvDetail
        $cwdOk = ([string]$payload.cwd).TrimEnd('\') -ieq ([string]$tree).TrimEnd('\')
        Check $name 'working-directory' $cwdOk ("expected=$tree actual=$($payload.cwd)")
    }

    Check $name 'stderr' ($stderr.Trim() -ceq 'ARGS-ECHO-STDERR') ("actual=<{0}>" -f $stderr.Trim())
}

$total = @($script:results).Count
$failed = @($script:results | Where-Object { -not $_.Pass }).Count
$passed = $total - $failed
$report = [pscustomobject]@{
    Tool       = 'hy4-args-regression'
    GeneratedAt = (Get-Date).ToString('o')
    FixtureExe = $exe
    Tree       = $tree
    Host       = [pscustomobject]@{ Version=$PSVersionTable.PSVersion.ToString(); Edition=$PSVersionTable.PSEdition }
    Total      = $total
    Passed     = $passed
    Failed     = $failed
    Cases      = @($cases)
    Checks     = @($script:results)
}
[System.IO.File]::WriteAllText((Join-Path $OutputDir 'args-regression-report.json'), ($report | ConvertTo-Json -Depth 8))
Write-Output ("ARGS-REGRESSION total={0} passed={1} failed={2}" -f $total, $passed, $failed)
Write-Output ("ARGS-REGRESSION REPORT " + (Join-Path $OutputDir 'args-regression-report.json'))
if ($failed -gt 0) { exit 1 }
exit 0
