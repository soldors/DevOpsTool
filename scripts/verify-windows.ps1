<#
.SYNOPSIS
OpsTool HY4 Windows regression gate + build acceptance. Parameterized entry
that runs the same toolchain against two independent worktrees and reconciles
per-test status. Product code and UI test assertions are never modified.

The FINAL exit code is decided jointly by per-test status AND by stage/chunk
health: a package-level failure, a non-zero process exit, an unconfirmed exit
status, or a failed test-discovery can NEVER yield a passing gate even when
every individually-observed test is "pass".
#>
[CmdletBinding()]
param(
    [string]$Tree = (Split-Path -Parent $PSScriptRoot),
    [Parameter(Mandatory=$true)][string]$CandidateSha,
    [string]$BaselineTree = '',
    [string]$BaselineSha = '',
    [Parameter(Mandatory=$true)][string]$OutputDir,
    [ValidateSet('quick','full')][string]$Mode = 'quick',
    [switch]$IncludeBuild,
    [ValidateSet('gdi','d2d')][string]$Render = 'gdi',
    [int]$GoTestTimeoutSec = 60,
    [int]$WallTimeoutSec = 90,
    [int]$ChunkSize = 40,
    [string]$GoExe = 'go',
    [string]$Runner = '',
    [string[]]$Tests = @(),
    [switch]$SkipDesktop,
    [int]$SmokeTimeoutSec = 30,
    [switch]$Win7,
    [string]$GoExeWin7 = ''
)

$ErrorActionPreference = 'Stop'
$libPath = Join-Path $PSScriptRoot 'verify/lib.ps1'
. $libPath

function Fail-Input { param([string]$m) Write-Hy4 "BAD_INPUT: $m"; exit $script:HY4_EXIT.BAD_INPUT }

# ---- Resolve paths first (absolute; no hard-coded install/user dirs) -------
$treePath = (Resolve-Path -LiteralPath $Tree -ErrorAction SilentlyContinue).Path
if (-not $treePath) { Fail-Input "Tree not found: $Tree" }
$Tree = $treePath
if ($BaselineTree -eq '') {
    $BaselineTree = $Tree
} else {
    $basePath = (Resolve-Path -LiteralPath $BaselineTree -ErrorAction SilentlyContinue).Path
    if (-not $basePath) { Fail-Input "BaselineTree not found: $BaselineTree" }
    $BaselineTree = $basePath
}
if ($BaselineSha -eq '') { $BaselineSha = $CandidateSha }

# ---- Resolve SHA labels to unique full commits (exact or short) ------------
$candResolve = Resolve-CommitSha -Tree $Tree -Sha $CandidateSha
if (-not $candResolve.Ok) { Fail-Input "CandidateSha cannot be uniquely resolved: $CandidateSha ($($candResolve.Error))" }
$resolvedCandidate = $candResolve.Full
$baseResolve = Resolve-CommitSha -Tree $BaselineTree -Sha $BaselineSha
if (-not $baseResolve.Ok) { Fail-Input "BaselineSha cannot be uniquely resolved: $BaselineSha ($($baseResolve.Error))" }
$resolvedBaseline = $baseResolve.Full

$outRoot = (Resolve-Path -LiteralPath (Split-Path -Parent $OutputDir) -ErrorAction SilentlyContinue).Path
if (-not $outRoot) { New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null; $outRoot = (Resolve-Path $OutputDir).Path }
$outDir = Join-Path $outRoot (Split-Path -Leaf $OutputDir)
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

# ---- Verify HEAD matches resolved full SHA --------------------------------
$candCheck = Test-TreeMatches -Tree $Tree -ExpectedSha $CandidateSha -ResolvedFull $resolvedCandidate
if (-not $candCheck.Ok) { Fail-Input "Candidate HEAD $($candCheck.Head) != resolved $resolvedCandidate" }
$baseCheck = Test-TreeMatches -Tree $BaselineTree -ExpectedSha $BaselineSha -ResolvedFull $resolvedBaseline
if (-not $baseCheck.Ok) { Fail-Input "Baseline HEAD $($baseCheck.Head) != resolved $resolvedBaseline" }
Write-Hy4 "candidate HEAD=$($candCheck.ShortHead)  baseline HEAD=$($baseCheck.ShortHead)"

# ---- Environment fingerprints (both sides) -------------------------------
$candEnv = Get-EnvFingerprint -Tree $Tree -Render $Render -GoExe $GoExe
$baseEnv = Get-EnvFingerprint -Tree $BaselineTree -Render $Render -GoExe $GoExe
if ($candEnv.Desktop.State -in @('headless','no-shell') -and -not $SkipDesktop) {
    Write-Hy4 "WARN desktop state=$($candEnv.Desktop.State); native UI results will be scoped"
}
$unverified = @()

# ---- Test discovery: distinguish discovery failure from explicit no-match --
function Invoke-TestDiscovery {
    param([string]$Root)
    Push-Location -LiteralPath $Root
    try {
        $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
        $out = & $GoExe test -list '^Test' ./cmd/opstool 2>&1
        $ec = $LASTEXITCODE
        $ErrorActionPreference = $old
    } finally { Pop-Location }
    $all = @($out | Where-Object { $_ -match '^Test' })
    return [pscustomobject]@{ Ok=($ec -eq 0); ExitCode=$ec; Tests=@($all); Output=($out | Out-String) }
}

$discovery = Invoke-TestDiscovery -Root $Tree
if (-not $discovery.Ok) {
    # Test list command failed (e.g. compile error in package). This is a gate
    # failure and must never be mistaken for an empty explicit selection.
    $rep = [pscustomobject]@{
        Tool='hy4-windows-verification'; Version=$script:HY4_VERSION; GeneratedAt=(Get-Date).ToString('o')
        Mode=$Mode; Render=$Render
        Candidate=[pscustomobject]@{ Head=$candCheck.Head; Short=$candCheck.ShortHead; Tree=$Tree; Env=$candEnv }
        Baseline=[pscustomobject]@{ Head=$baseCheck.Head; Short=$baseCheck.ShortHead; Tree=$BaselineTree; Env=$baseEnv }
        Selection=[pscustomobject]@{ Mode=$Mode; Explicit=($Tests.Count -gt 0); Count=0; Tests=@() }
        Discovery=[pscustomobject]@{ Ok=$false; ExitCode=$discovery.ExitCode; Output=$discovery.Output;
            Reason='test-list-command-failed' }
        CandidateRuns=@(); BaselineRuns=@(); CandidateStatus=@{}; BaselineStatus=@{}
        CoreInternal=$null; Vet=$null; Build=$null
        Reconcile=[pscustomobject]@{ CommonFailures=@(); CommonHangs=@(); CommonOtherBad=@();
            CandidateOnly=@(); BaselineOnly=@(); NotRun=@(); Unstable=@(); CandidateBadCount=0 }
        Unverified=@('test-discovery (test -list command failed; no tests executed)')
        GateDecision=[pscustomobject]@{ Pass=$false; ExitCode=$script:HY4_EXIT.FAIL;
            Reasons=@('test-discovery-failed') }
    }
    [System.IO.File]::WriteAllText((Join-Path $outDir 'report.json'), ($rep | ConvertTo-Json -Depth 12))
    Write-Hy4 "DISCOVERY FAILED exit=$($discovery.ExitCode) (test -list); gate=FAIL"
    exit $script:HY4_EXIT.FAIL
}

$all = $discovery.Tests
if ($Tests.Count -gt 0) {
    $selected = @($Tests | Sort-Object -Unique)
    # Explicit selection with no match is reported distinctly, not a discovery failure.
    $matched = @($selected | Where-Object { $all -contains $_ })
    if ($matched.Count -eq 0) {
        Write-Hy4 "explicit selection has 0 matches; no tests will execute"
        $unverified += "explicit-selection-no-match: $($selected -join ',')"
    }
    Write-Hy4 "using explicit test selection ($($selected.Count)); matched=$($matched.Count)"
} else {
    $problem = @('TestReviewSQLShowsCurrentTabAfterAddingMany','TestV34UIAObjectDetailLabel',
                 'TestV4ExpandableRowTogglesOnClickAndDoubleClick')
    if ($Mode -eq 'full') { $selected = @($all | Sort-Object -Unique) }
    else {
        $representative = @()
        foreach ($t in $problem) { if ($all -contains $t) { $representative += $t } }
        $sample = @($all | Where-Object { $_ -match 'Smoke|Native|Query|Tab|Result|Hit|Wind' } | Select-Object -First 12)
        foreach ($t in $sample) { if ($representative -notcontains $t) { $representative += $t } }
        $selected = @($representative | Sort-Object -Unique)
    }
    Write-Hy4 "selected $($selected.Count) tests for mode=$Mode"
}
Write-Hy4 ("desktop candidate=" + $candEnv.Desktop.State + " baseline=" + $baseEnv.Desktop.State + " skipDesktop=$([bool]$SkipDesktop)")

# ---- Run a side (candidate / baseline) with chunking ----------------------
function Invoke-Side {
    param([string]$Root, [string]$Label, [string[]]$Names, [string]$RunnerScript = '')
    $sideDir = Join-Path $outDir $Label
    $dataDir = Join-Path $sideDir 'isolated-data'
    New-Item -ItemType Directory -Force -Path $dataDir | Out-Null
    $statusMap = @{}
    $runs = @()
    $chunks = Split-IntoChunks -Names $Names -Size $ChunkSize
    $ci = 0
    foreach ($chunk in $chunks) {
        $ci++
        $log = Join-Path $sideDir ("chunk-{0:D2}.jsonl" -f $ci)
        $chunkArgs = @{
            Names=$chunk; Tree=$Root; LogPath=$log; GoExe=$GoExe; Package='./cmd/opstool'
            DataDir=$dataDir; GoTestTimeoutSec=$GoTestTimeoutSec; WallTimeoutSec=$WallTimeoutSec
        }
        if ($RunnerScript -ne '') { $chunkArgs['RunnerScript'] = $RunnerScript }
        $r = Invoke-TestChunk @chunkArgs
        foreach ($k in $r.Status.Keys) { $statusMap[$k] = $r.Status[$k] }
        $runs += [pscustomobject]@{
            Chunk=$ci; Count=$chunk.Count; Pid=$r.Pid; ExitCode=$r.ExitCode;
            ExitCodeSource=$r.ExitCodeSource; ExitConfirmed=$r.ExitConfirmed;
            PackageFail=$r.PackageFail; TimedOut=$r.TimedOut; Infra=$r.Infra; Log=$r.LogPath
        }
        Write-Hy4 ("$Label chunk $ci/$($chunks.Count): " + (@($r.Status.Values | Group-Object | ForEach-Object { "$($_.Name)=$($_.Count)" }) -join ' '))
    }
    return [pscustomobject]@{ Status=$statusMap; Runs=@($runs); DataDir=$dataDir }
}

$cand = [pscustomobject]@{ Status=@{}; Runs=@(); DataDir=$null }
$base = [pscustomobject]@{ Status=@{}; Runs=@(); DataDir=$null }
if ($SkipDesktop) {
    $unverified += 'native-ui-tests (skipped by -SkipDesktop; no UI test process started)'
    Write-Hy4 'SkipDesktop: native UI tests NOT started'
} else {
    $cand = Invoke-Side -Root $Tree -Label 'candidate' -Names $selected
    $base = Invoke-Side -Root $BaselineTree -Label 'baseline' -Names $selected
}

# ---- Core (internal) + vet : full profile ---------------------------------
$coreCand = $null; $coreBase = $null; $vetCand = $null; $vetBase = $null
if ($Mode -eq 'full') {
    Write-Hy4 'full: running internal Core tests + go vet on both sides'
    $coreCand = Invoke-InternalTests -Tree $Tree -LogPath (Join-Path $outDir 'candidate/internal.jsonl') `
        -GoExe $GoExe -GoTestTimeoutSec $GoTestTimeoutSec -WallTimeoutSec ([Math]::Max($WallTimeoutSec,180))
    $coreBase = Invoke-InternalTests -Tree $BaselineTree -LogPath (Join-Path $outDir 'baseline/internal.jsonl') `
        -GoExe $GoExe -GoTestTimeoutSec $GoTestTimeoutSec -WallTimeoutSec ([Math]::Max($WallTimeoutSec,180))
    $vetCand = Invoke-GoVet -Tree $Tree -LogPath (Join-Path $outDir 'candidate/vet.log') -GoExe $GoExe -WallTimeoutSec ([Math]::Max($WallTimeoutSec,120))
    $vetBase = Invoke-GoVet -Tree $BaselineTree -LogPath (Join-Path $outDir 'baseline/vet.log') -GoExe $GoExe -WallTimeoutSec ([Math]::Max($WallTimeoutSec,120))
    Write-Hy4 ("internal candidate exit=$($coreCand.ExitCode) baseline exit=$($coreBase.ExitCode); vet candidate=$($vetCand.ExitCode) baseline=$($vetBase.ExitCode)")
}

# ---- Build acceptance : only when explicitly requested --------------------
$buildResult = $null
if ($IncludeBuild) {
    Write-Hy4 'IncludeBuild: running build-acceptance on candidate tree'
    $buildResult = Invoke-BuildAcceptance -Tree $Tree -ExpectedSha $resolvedCandidate `
        -OutputDir (Join-Path $outDir 'build') -GoExe $GoExe -SmokeTimeoutSec $SmokeTimeoutSec `
        -Win7:$Win7 -GoExeWin7 $GoExeWin7
} elseif ($Mode -eq 'full') {
    $unverified += 'build-acceptance (full profile expects -IncludeBuild; not run this invocation)'
}

# ---- Targeted rerun for unstable evidence (only on candidate-side anomalies) -
$rerunStatus = @{}
$rerunRuns = @()
$anomalies = @($cand.Status.GetEnumerator() | Where-Object { $_.Value -in @('fail','hang','interrupted','infra') } | ForEach-Object { [string]$_.Key })
if ($anomalies.Count -gt 0 -and -not $SkipDesktop) {
    $rerunDir = Join-Path $outDir 'candidate/rerun'
    New-Item -ItemType Directory -Force -Path $rerunDir | Out-Null
    $ci = 0
    foreach ($anom in ($anomalies | Select-Object -First 20)) {
        $ci++
        $rlog = Join-Path $rerunDir ("rerun-{0:D2}.jsonl" -f $ci)
        $r = Invoke-TestChunk -Names @($anom) -Tree $Tree -LogPath $rlog -GoExe $GoExe `
            -Package './cmd/opstool' -DataDir (Join-Path $outDir 'candidate/isolated-data') `
            -GoTestTimeoutSec $GoTestTimeoutSec -WallTimeoutSec $WallTimeoutSec
        if ($r.Status.ContainsKey($anom)) { $rerunStatus[$anom] = $r.Status[$anom] }
        $rerunRuns += [pscustomobject]@{ Test=$anom; First=$cand.Status[$anom]; Rerun=$r.Status[$anom];
            ExitCode=$r.ExitCode; TimedOut=$r.TimedOut; Log=$r.LogPath }
        Write-Hy4 "rerun ${anom}: first=$($cand.Status[$anom]) rerun=$($r.Status[$anom])"
    }
}

# ---- Reconcile (Unstable is backed by real rerun evidence) ----------------
$recon = New-ReconcileReport -Candidate $cand.Status -Baseline $base.Status -AllTests $selected -RerunStatus $rerunStatus

# ---- Gate decision: per-test status + stage/chunk health ------------------
$reasons = @()
if ($Mode -eq 'full') {
    if ($SkipDesktop) { $reasons += 'missing-required-stage:native-ui-tests' }
    if ($null -eq $buildResult) { $reasons += 'missing-required-stage:build-acceptance' }
}
if (@($recon.CandidateOnly).Count -gt 0) { $reasons += 'candidate-only-failure' }
$badStates = @('fail','hang','interrupted','infra','not_run')
foreach ($k in $cand.Status.Keys) { if ($cand.Status[$k] -in $badStates) { $reasons += "candidate-case:$k=$($cand.Status[$k])" } }
foreach ($r in @($cand.Runs) + @($base.Runs)) {
    if ($r.TimedOut) { $reasons += "chunk-timeout:pid=$($r.Pid)" }
    if ($r.Infra) { $reasons += "chunk-infra:pid=$($r.Pid)" }
    if ($r.PackageFail) { $reasons += "package-fail:pid=$($r.Pid)" }
    if (-not $r.ExitConfirmed) { $reasons += "exit-unconfirmed:pid=$($r.Pid)" }
    elseif ($null -ne $r.ExitCode -and [string]$r.ExitCode -ne '0' -and [string]$r.ExitCode -ne 'KILLED_TIMEOUT') {
        $reasons += "chunk-nonzero:pid=$($r.Pid):exit=$($r.ExitCode)"
    }
}
foreach ($stageName in @('CoreInternal','Vet')) {
    foreach ($sideResult in @(
        [pscustomobject]@{ Side='candidate'; Result=$(if ($stageName -eq 'CoreInternal') { $coreCand } else { $vetCand }) }
        [pscustomobject]@{ Side='baseline';  Result=$(if ($stageName -eq 'CoreInternal') { $coreBase } else { $vetBase }) }
    )) {
        $pair = $sideResult.Result
        if ($null -ne $pair) {
            if ($pair.TimedOut) { $reasons += "${stageName}-timeout:$($sideResult.Side)" }
            if (-not $pair.ExitConfirmed) { $reasons += "${stageName}-exit-unconfirmed:$($sideResult.Side)" }
            elseif ($null -eq $pair.ExitCode -or [string]$pair.ExitCode -ne '0') {
                $reasons += "${stageName}-nonzero:$($sideResult.Side):exit=$($pair.ExitCode)"
            }
        }
    }
}
if ($null -ne $buildResult) {
    if (-not [string]::IsNullOrEmpty($buildResult.StageError)) { $reasons += "build-stage-error:$($buildResult.StageError)" }
    if (-not $buildResult.Pass) { $reasons += "build-acceptance-failed:bad=$($buildResult.Bad)" }
}
if ($unverified -match '^explicit-selection-no-match') { $reasons += 'explicit-selection-no-match' }

$gateExit = $script:HY4_EXIT.PASS
if ($reasons -contains 'candidate-only-failure') { $gateExit = $script:HY4_EXIT.CANDIDATE }
elseif ($reasons.Count -gt 0) { $gateExit = $script:HY4_EXIT.FAIL }

$report = [pscustomobject]@{
    Tool            = 'hy4-windows-verification'
    Version         = $script:HY4_VERSION
    GeneratedAt     = (Get-Date).ToString('o')
    Mode            = $Mode
    Render          = $Render
    SkipDesktop     = [bool]$SkipDesktop
    Candidate       = [pscustomobject]@{ Head=$candCheck.Head; Resolved=$resolvedCandidate; Short=$candCheck.ShortHead; Tree=$Tree; Env=$candEnv }
    Baseline        = [pscustomobject]@{ Head=$baseCheck.Head; Resolved=$resolvedBaseline; Short=$baseCheck.ShortHead; Tree=$BaselineTree; Env=$baseEnv }
    Selection       = [pscustomobject]@{ Mode=$Mode; Explicit=($Tests.Count -gt 0); Count=$selected.Count; Tests=@($selected) }
    Discovery       = [pscustomobject]@{ Ok=$true; ExitCode=$discovery.ExitCode; Listed=$all.Count }
    CandidateRuns   = @($cand.Runs)
    BaselineRuns    = @($base.Runs)
    CandidateStatus = $cand.Status
    BaselineStatus  = $base.Status
    CoreInternal    = if ($coreCand) { [pscustomobject]@{ Candidate=$coreCand; Baseline=$coreBase } } else { $null }
    Vet             = if ($vetCand) { [pscustomobject]@{ Candidate=$vetCand; Baseline=$vetBase } } else { $null }
    Build           = $buildResult
    Rerun           = @($rerunRuns)
    Reconcile       = $recon
    Unverified      = @($unverified)
    GateDecision    = [pscustomobject]@{ Pass=($gateExit -eq $script:HY4_EXIT.PASS); ExitCode=$gateExit; Reasons=@($reasons) }
}
$reportPath = Join-Path $outDir 'report.json'
[System.IO.File]::WriteAllText($reportPath, ($report | ConvertTo-Json -Depth 14))
Write-Hy4 "REPORT $reportPath"
Write-Hy4 ("reconcile: commonFail={0} commonHang={1} candOnly={2} baseOnly={3} notRun={4} unstable={5}" -f `
    @($recon.CommonFailures).Count, @($recon.CommonHangs).Count, @($recon.CandidateOnly).Count, `
    @($recon.BaselineOnly).Count, @($recon.NotRun).Count, @($recon.Unstable).Count)
Write-Hy4 ("GATE exit=$gateExit reasons=" + (@($reasons) -join ';'))
exit $gateExit
