# hy4-windows-verification · shared library
# Reusable regression-gate primitives: env fingerprint, subprocess runner with
# precise process-tree cleanup, go test -json classification, reconciliation.
# PowerShell 5.1 compatible (no ??/?. / ternary / -AsHashtable).

$script:HY4_VERSION = '1.0.0'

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

function Test-TreeMatches {
    param([string]$Tree, [string]$ExpectedSha)
    $head = Get-TreeHead -Tree $Tree
    $short = if ($ExpectedSha.Length -ge 8) { $ExpectedSha.Substring(0,8) } else { $ExpectedSha }
    $headShort = if ($head -and $head.Length -ge 8) { $head.Substring(0,8) } else { '' }
    return [pscustomobject]@{
        Head      = $head
        Expected  = $ExpectedSha
        Ok        = ($head -eq $ExpectedSha -or $headShort -eq $short)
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
    $p = Start-Process -FilePath $exe `
        -ArgumentList $argv `
        -WorkingDirectory $Tree -RedirectStandardOutput $LogPath -RedirectStandardError $StdErrPath `
        -PassThru -WindowStyle Hidden

    $startedPid = $p.Id
    $timedOut = $false
    $code = $null
    if (-not $p.WaitForExit(($WallTimeoutSec * 1000))) {
        $timedOut = $true
        # Kill ONLY the tree we started, by exact PID. Never match by name.
        taskkill /PID $startedPid /T /F 2>$null | Out-Null
        $code = 'KILLED_TIMEOUT'
    } else {
        # Flush async stdout/stderr handlers before reading ExitCode (.NET rule).
        $p.WaitForExit()
        $p.Refresh()
        $code = $p.ExitCode
    }
    # Fixture mode: a sidecar file is the authoritative exit code (some hosts
    # do not surface ExitCode on a redirected hidden Start-Process child).
    if ($RunnerScript -ne '' -and $env:HY4_FIXTURE_EXIT_FILE) {
        $ef = $env:HY4_FIXTURE_EXIT_FILE
        if (Test-Path -LiteralPath $ef) {
            $code = [int]([System.IO.File]::ReadAllText($ef)).Trim()
        }
    }

    $events = Read-JsonTestEvents -LogPath $LogPath
    $statusMap = Get-TestStatuses -Events $events
    $infra = Test-InfraFailure -StdErrPath $StdErrPath -Events $events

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
    # Effective exit code: when the host hides ExitCode, derive it from package
    # terminal events. Record the source honestly in the result object.
    $codeEff = $code; $codeSource = 'process'
    if ($null -eq $code -and -not $timedOut) {
        $codeSource = 'package-event'
        if ($pkgFail) { $codeEff = 1 } elseif ($pkgPass) { $codeEff = 0 } else { $codeEff = $null }
    }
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
        Names       = $Names
        Pattern     = $pattern
        Pid         = $startedPid
        ExitCode    = $codeEff
        ExitCodeSource = $codeSource
        TimedOut    = $timedOut
        Infra       = $infra
        LogPath     = $LogPath
        StdErrPath  = $StdErrPath
        Status      = $classified
        WallMs      = 0
        CleanupDone = $true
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
    $p = Start-Process -FilePath $GoExe `
        -ArgumentList @('test','-json','-count=1','-timeout',"${GoTestTimeoutSec}s",'./internal/...') `
        -WorkingDirectory $Tree -RedirectStandardOutput $LogPath -RedirectStandardError $StdErrPath `
        -PassThru -WindowStyle Hidden
    $pid0 = $p.Id; $timedOut = $false
    if (-not $p.WaitForExit(($WallTimeoutSec * 1000))) {
        $timedOut = $true; taskkill /PID $pid0 /T /F 2>$null | Out-Null; $code = 'KILLED_TIMEOUT'
    } else { $p.WaitForExit(); $p.Refresh(); $code = $p.ExitCode }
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
        Pid=$pid0; ExitCode=$code; TimedOut=$timedOut; LogPath=$LogPath;
        StdErrPath=$StdErrPath; ByPackage=$byPkg; CleanupDone=$true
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
    $p = Start-Process -FilePath $GoExe `
        -ArgumentList @('vet','./cmd/opstool','./internal/...') `
        -WorkingDirectory $Tree -RedirectStandardOutput $LogPath -RedirectStandardError ($LogPath + '.err') `
        -PassThru -WindowStyle Hidden
    $pid0 = $p.Id; $timedOut = $false
    if (-not $p.WaitForExit(($WallTimeoutSec * 1000))) {
        $timedOut = $true; taskkill /PID $pid0 /T /F 2>$null | Out-Null; $code = 'KILLED_TIMEOUT'
    } else { $p.WaitForExit(); $p.Refresh(); $code = $p.ExitCode }
    return [pscustomobject]@{ Pid=$pid0; ExitCode=$code; TimedOut=$timedOut; LogPath=$LogPath; CleanupDone=$true }
}

# Reconcile two status maps into the required report groups.
function New-ReconcileReport {
    param(
        [hashtable]$Candidate,
        [hashtable]$Baseline,
        [string[]]$AllTests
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

# dot-source compatible: functions/variables are intentionally global to caller.
