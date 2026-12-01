# hy4-windows-verification · shared library
# Reusable regression-gate primitives: env fingerprint, subprocess runner with
# precise process-tree cleanup, go test -json classification, reconciliation.
# PowerShell 5.1 compatible (no ??/?. / ternary / -AsHashtable).

$script:HY4_VERSION = '1.1.0'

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
    if ($RunnerScript -ne '' -and $env:HY4_FIXTURE_EXIT_FILE) {
        $codeSource = 'fixture-sidecar'   # set before sidecar consumption below
    }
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
        WallMs        = 0
        CleanupDone   = $true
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
        Pid=$pid0; ExitCode=$code; ExitConfirmed=(($null -ne $code) -or $timedOut)
        TimedOut=$timedOut; LogPath=$LogPath;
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
    return [pscustomobject]@{ Pid=$pid0; ExitCode=$code; ExitConfirmed=(($null -ne $code) -or $timedOut); TimedOut=$timedOut; LogPath=$LogPath; CleanupDone=$true }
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
    $win7Args = @()
    if ($Win7) {
        if ([string]::IsNullOrEmpty($GoExeWin7)) {
            return [pscustomobject]@{ Pass=$false; Bad=1; StageError='-Win7 requires -GoExeWin7';
                BuildExit=$null; Artifacts=@(); Smoke=@(); ManifestPath=$null }
        }
        $win7Args = @('-Win7','-GoExe',$GoExeWin7)
    }
    Write-Hy4 "build start: $buildScript (GoExe=$resolvedGo Win7=$([bool]$Win7))"
    $buildStart = [DateTime]::UtcNow
    $oldEap = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    # build.ps1 is itself a PowerShell script: its `exit N` updates the GLOBAL
    # LASTEXITCODE. Assigning a function-local $LASTEXITCODE here would shadow
    # it and make a failing build look like exit 0.
    $global:LASTEXITCODE = 0
    $out = & $buildScript -GoExe $resolvedGo -Arch 'all' @win7Args 2>&1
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
        $p = Start-Process -FilePath $f -ArgumentList @('-smoke','-render','gdi') -WorkingDirectory $Tree `
            -RedirectStandardOutput $smokeLog -RedirectStandardError ($smokeLog + '.err') `
            -PassThru -WindowStyle Hidden
        $pid0 = $p.Id; $to = $false; $exitSource = 'process'
        if (-not $p.WaitForExit(($SmokeTimeoutSec*1000))) {
            $to = $true; taskkill /PID $pid0 /T /F 2>$null | Out-Null; $scode = 'KILLED_TIMEOUT'
        } else {
            $p.WaitForExit(); $p.Refresh(); $scode = $p.ExitCode
        }
        $sout = ''
        if (Test-Path $smokeLog) { $sout = (Get-Content $smokeLog -Raw -ErrorAction SilentlyContinue).Trim() }
        if (-not $to -and $null -eq $scode) {
            $exitSource = 'self-test-marker'
            if ($sout -match 'FAIL') { $scode = 1 } elseif ($sout -match 'PASS') { $scode = 0 } else { $scode = 'UNKNOWN' }
        }
        $smoke += [pscustomobject]@{ Arch=$suffix; Pid=$pid0; ExitCode=$scode; ExitCodeSource=$exitSource;
            TimedOut=$to; Log=$smokeLog; Output=$sout }
        Write-Hy4 "smoke $suffix exit=$scode source=$exitSource timeout=$to"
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
    foreach ($s in $smoke) { if ($s.TimedOut -or $s.ExitCode -ne 0) { $bad++ } }
    if ($buildExit -ne 0) { $bad++ }
    Write-Hy4 "build-acceptance bad=$bad artifacts=$($artifacts.Count) smoke=$($smoke.Count)"
    return [pscustomobject]@{
        Pass=($bad -eq 0); Bad=$bad; BuildExit=$buildExit; Manifest=$manifest
        ManifestPath=$manifestPath; Artifacts=@($artifacts); Smoke=@($smoke); StageError=''
    }
}

# dot-source compatible: functions/variables are intentionally global to caller.
