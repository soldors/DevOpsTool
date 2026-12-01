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

# OutputDir is used verbatim (absolute path). Do not append its leaf again when
# the parent did not exist yet.
$outDir = [System.IO.Path]::GetFullPath($OutputDir)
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

# ---- Test discovery: candidate and baseline are discovered separately -------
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

$candDiscovery = Invoke-TestDiscovery -Root $Tree
$baseDiscovery = Invoke-TestDiscovery -Root $BaselineTree
if ((-not $candDiscovery.Ok) -or (-not $baseDiscovery.Ok)) {
    # Test list command failed on at least one side (e.g. compile error in the
    # package). This is a gate failure and must never be mistaken for an empty
    # explicit selection.
    $failedSides = @()
    if (-not $candDiscovery.Ok) { $failedSides += 'candidate' }
    if (-not $baseDiscovery.Ok) { $failedSides += 'baseline' }
    $discoveryExit = if (-not $candDiscovery.Ok) { $candDiscovery.ExitCode } else { $baseDiscovery.ExitCode }
    $rep = [pscustomobject]@{
        Tool='hy4-windows-verification'; Version=$script:HY4_VERSION; GeneratedAt=(Get-Date).ToString('o')
        Mode=$Mode; Render=$Render
        Candidate=[pscustomobject]@{ Head=$candCheck.Head; Short=$candCheck.ShortHead; Tree=$Tree; Env=$candEnv }
        Baseline=[pscustomobject]@{ Head=$baseCheck.Head; Short=$baseCheck.ShortHead; Tree=$BaselineTree; Env=$baseEnv }
        Selection=[pscustomobject]@{ Mode=$Mode; Explicit=($Tests.Count -gt 0); Count=0; Tests=@(); Candidate=@(); Baseline=@() }
        Discovery=[pscustomobject]@{ Ok=$false; ExitCode=$discoveryExit;
            Reason=('test-list-command-failed:' + ($failedSides -join ','));
            Candidate=[pscustomobject]@{ Ok=$candDiscovery.Ok; ExitCode=$candDiscovery.ExitCode; Listed=@($candDiscovery.Tests).Count; Output=$candDiscovery.Output }
            Baseline=[pscustomobject]@{ Ok=$baseDiscovery.Ok; ExitCode=$baseDiscovery.ExitCode; Listed=@($baseDiscovery.Tests).Count; Output=$baseDiscovery.Output } }
        Inventory=[pscustomobject]@{ CandidateOnlyExists=@(); BaselineOnlyExists=@(); Common=@();
            CandidateNotSelected=@(); BaselineNotSelected=@() }
        CandidateRuns=@(); BaselineRuns=@(); CandidateStatus=@{}; BaselineStatus=@{}
        CoreInternal=$null; Vet=$null; Build=$null
        Reconcile=[pscustomobject]@{ CommonFailures=@(); CommonHangs=@(); CommonOtherBad=@();
            CandidateOnly=@(); BaselineOnly=@(); NotRun=@(); Unstable=@(); CandidateBadCount=0 }
        Unverified=@('test-discovery (test -list command failed; no tests executed)')
        GateDecision=[pscustomobject]@{ Pass=$false; ExitCode=$script:HY4_EXIT.FAIL;
            Reasons=@('test-discovery-failed') }
    }
    [System.IO.File]::WriteAllText((Join-Path $outDir 'report.json'), ($rep | ConvertTo-Json -Depth 14))
    Write-Hy4 ("DISCOVERY FAILED candidate=$($candDiscovery.ExitCode) baseline=$($baseDiscovery.ExitCode); gate=FAIL")
    exit $script:HY4_EXIT.FAIL
}

$candAll = @($candDiscovery.Tests | Sort-Object -Unique)
$baseAll = @($baseDiscovery.Tests | Sort-Object -Unique)
$candSet = @{}; foreach ($t in $candAll) { $candSet[$t] = $true }
$baseSet = @{}; foreach ($t in $baseAll) { $baseSet[$t] = $true }
$union = @((@($candAll) + @($baseAll)) | Sort-Object -Unique)
$onlyCandExists = @($candAll | Where-Object { -not $baseSet.ContainsKey($_) })
$onlyBaseExists = @($baseAll | Where-Object { -not $candSet.ContainsKey($_) })
$commonExists = @($candAll | Where-Object { $baseSet.ContainsKey($_) })

function Select-TestsForProfile {
    param([string[]]$AllTests, [string]$Mode)
    if ($Mode -eq 'full') { return @($AllTests | Sort-Object -Unique) }
    $problem = @('TestReviewSQLShowsCurrentTabAfterAddingMany','TestV34UIAObjectDetailLabel',
                 'TestV4ExpandableRowTogglesOnClickAndDoubleClick')
    $representative = @()
    foreach ($t in $problem) { if ($AllTests -contains $t) { $representative += $t } }
    $sample = @($AllTests | Where-Object { $_ -match 'Smoke|Native|Query|Tab|Result|Hit|Wind' } | Select-Object -First 12)
    foreach ($t in $sample) { if ($representative -notcontains $t) { $representative += $t } }
    return @($representative | Sort-Object -Unique)
}

# Selection is per side: a test that exists on only one side must still be
# executed on that side and reported, instead of silently disappearing.
if ($Tests.Count -gt 0) {
    $requested = @($Tests | Sort-Object -Unique)
    $candSelected = @($requested | Where-Object { $candSet.ContainsKey($_) })
    $baseSelected = @($requested | Where-Object { $baseSet.ContainsKey($_) })
    if ($candSelected.Count -eq 0 -and $baseSelected.Count -eq 0) {
        Write-Hy4 "explicit selection has 0 matches on both sides; no tests will execute"
        $unverified += "explicit-selection-no-match: $($requested -join ',')"
    }
    $candMissing = @($requested | Where-Object { -not $candSet.ContainsKey($_) })
    $baseMissing = @($requested | Where-Object { -not $baseSet.ContainsKey($_) })
    $missingBoth = @($requested | Where-Object { ($candMissing -contains $_) -and ($baseMissing -contains $_) })
    if ($missingBoth.Count -gt 0) {
        # A name the caller explicitly asked for but neither side can discover
        # is an incomplete gate, even if other requested tests pass.
        $unverified += "explicit-selection-not-present:both:$($missingBoth -join ',')"
    }
    if ($candSelected.Count -gt 0 -or $baseSelected.Count -gt 0) {
        if ($candMissing.Count -gt 0) { $unverified += "explicit-selection-not-present:candidate:$($candMissing -join ',')" }
        if ($baseMissing.Count -gt 0) { $unverified += "explicit-selection-not-present:baseline:$($baseMissing -join ',')" }
    }
    Write-Hy4 "using explicit test selection ($($requested.Count)); candidateMatched=$($candSelected.Count) baselineMatched=$($baseSelected.Count)"
} else {
    $candSelected = @(Select-TestsForProfile -AllTests $candAll -Mode $Mode)
    $baseSelected = @(Select-TestsForProfile -AllTests $baseAll -Mode $Mode)
    Write-Hy4 "selected for mode=$Mode candidate=$($candSelected.Count) baseline=$($baseSelected.Count) (discovered candidate=$($candAll.Count) baseline=$($baseAll.Count))"
}
$selected = @((@($candSelected) + @($baseSelected)) | Sort-Object -Unique)
$quickEmptySelection = ($Tests.Count -eq 0) -and ($Mode -eq 'quick') -and (-not $SkipDesktop) -and ($selected.Count -eq 0)
if ($quickEmptySelection) {
    Write-Hy4 'desktop-enabled quick profile selected 0 tests; gate must fail'
    $unverified += 'quick-selection-empty (desktop quick profile selected 0 tests)'
}
$candNotSelected = @($candAll | Where-Object { $candSelected -notcontains $_ })
$baseNotSelected = @($baseAll | Where-Object { $baseSelected -notcontains $_ })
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
            PackageFail=$r.PackageFail; TimedOut=$r.TimedOut; Infra=$r.Infra; Log=$r.LogPath;
            CleanupDone=$r.CleanupDone; CleanupScope=$r.CleanupScope; CleanupError=$r.CleanupError
            ActiveProcessesAfter=$r.ActiveProcessesAfter; JobAssigned=$r.JobAssigned; DrainTimedOut=$r.DrainTimedOut
            BindingError=$r.BindingError; StartError=$r.StartError; WallMs=$r.WallMs
        }
        Write-Hy4 ("$Label chunk $ci/$($chunks.Count): " + (@($r.Status.Values | Group-Object | ForEach-Object { "$($_.Name)=$($_.Count)" }) -join ' '))
    }
    return [pscustomobject]@{ Status=$statusMap; Runs=@($runs); DataDir=$dataDir }
}

# Fill the union status map with the three non-run classes:
#   absent       - the test does not exist on this side at all
#   not_selected - it exists but the profile/explicit selection left it out
#   not_run      - it was selected but produced no terminal event
function Complete-SideStatus {
    param([hashtable]$Status, [string[]]$Discovered, [string[]]$Selected, [string[]]$Union)
    $out = @{}
    foreach ($t in $Union) {
        if ($Status.ContainsKey($t)) { $out[$t] = [string]$Status[$t] }
        elseif ($Selected -contains $t) { $out[$t] = 'not_run' }
        elseif ($Discovered -contains $t) { $out[$t] = 'not_selected' }
        else { $out[$t] = 'absent' }
    }
    return $out
}

$cand = [pscustomobject]@{ Status=@{}; Runs=@(); DataDir=$null }
$base = [pscustomobject]@{ Status=@{}; Runs=@(); DataDir=$null }
if ($SkipDesktop) {
    $unverified += 'native-ui-tests (skipped by -SkipDesktop; no UI test process started)'
    Write-Hy4 'SkipDesktop: native UI tests NOT started'
} else {
    $cand = Invoke-Side -Root $Tree -Label 'candidate' -Names $candSelected -RunnerScript $Runner
    $base = Invoke-Side -Root $BaselineTree -Label 'baseline' -Names $baseSelected -RunnerScript $Runner
}
$candStatus = @{}
$baseStatus = @{}
if (-not $SkipDesktop) {
    $candStatus = Complete-SideStatus -Status $cand.Status -Discovered $candAll -Selected $candSelected -Union $selected
    $baseStatus = Complete-SideStatus -Status $base.Status -Discovered $baseAll -Selected $baseSelected -Union $selected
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
$recon = New-ReconcileReport -Candidate $candStatus -Baseline $baseStatus -AllTests $selected -RerunStatus $rerunStatus

# ---- Gate decision: per-test status + stage/chunk health ------------------
$reasons = @()
if ($Mode -eq 'full') {
    if ($SkipDesktop) { $reasons += 'missing-required-stage:native-ui-tests' }
    if ($null -eq $buildResult) { $reasons += 'missing-required-stage:build-acceptance' }
}
if (@($recon.CandidateOnly).Count -gt 0) { $reasons += 'candidate-only-failure' }
foreach ($t in @($recon.BaselineOnly)) { $reasons += "baseline-only-failure:$t" }
$badStates = @('fail','hang','interrupted','infra','not_run')
foreach ($k in $candStatus.Keys) { if ($candStatus[$k] -in $badStates) { $reasons += "candidate-case:$k=$($candStatus[$k])" } }
foreach ($k in $baseStatus.Keys) { if ($baseStatus[$k] -in $badStates) { $reasons += "baseline-case:$k=$($baseStatus[$k])" } }
foreach ($r in @($cand.Runs) + @($base.Runs)) {
    if ($r.TimedOut) { $reasons += "chunk-timeout:pid=$($r.Pid)" }
    if ($r.Infra) { $reasons += "chunk-infra:pid=$($r.Pid)" }
    if ($r.PackageFail) { $reasons += "package-fail:pid=$($r.Pid)" }
    if (-not $r.ExitConfirmed) { $reasons += "exit-unconfirmed:pid=$($r.Pid)" }
    elseif ($null -ne $r.ExitCode -and [string]$r.ExitCode -ne '0' -and [string]$r.ExitCode -ne 'KILLED_TIMEOUT') {
        $reasons += "chunk-nonzero:pid=$($r.Pid):exit=$($r.ExitCode)"
    }
    if (-not $r.CleanupDone) { $reasons += "chunk-cleanup-failed:pid=$($r.Pid)" }
    if (-not [string]::IsNullOrEmpty([string]$r.StartError)) { $reasons += "chunk-start-failed:pid=$($r.Pid)" }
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
            if (-not $pair.CleanupDone) { $reasons += "${stageName}-cleanup-failed:$($sideResult.Side)" }
            if (-not [string]::IsNullOrEmpty([string]$pair.StartError)) { $reasons += "${stageName}-start-failed:$($sideResult.Side)" }
        }
    }
}
if ($null -ne $buildResult) {
    if (-not [string]::IsNullOrEmpty($buildResult.StageError)) { $reasons += "build-stage-error:$($buildResult.StageError)" }
    if (-not $buildResult.Pass) { $reasons += "build-acceptance-failed:bad=$($buildResult.Bad)" }
}
if ($unverified -match '^explicit-selection-no-match') { $reasons += 'explicit-selection-no-match' }
if ($unverified -match '^explicit-selection-not-present:both:') { $reasons += 'explicit-selection-not-present' }
if ($quickEmptySelection) { $reasons += 'quick-selection-empty' }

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
    Selection       = [pscustomobject]@{ Mode=$Mode; Explicit=($Tests.Count -gt 0); Count=$selected.Count; Tests=@($selected);
                        Candidate=@($candSelected); Baseline=@($baseSelected) }
    Discovery       = [pscustomobject]@{ Ok=$true; ExitCode=$candDiscovery.ExitCode; Listed=$candAll.Count;
                        Candidate=[pscustomobject]@{ Ok=$candDiscovery.Ok; ExitCode=$candDiscovery.ExitCode; Listed=$candAll.Count }
                        Baseline=[pscustomobject]@{ Ok=$baseDiscovery.Ok; ExitCode=$baseDiscovery.ExitCode; Listed=$baseAll.Count } }
    Inventory       = [pscustomobject]@{
                        CandidateOnlyExists=@($onlyCandExists); BaselineOnlyExists=@($onlyBaseExists); Common=@($commonExists)
                        CandidateNotSelected=@($candNotSelected); BaselineNotSelected=@($baseNotSelected) }
    CandidateRuns   = @($cand.Runs)
    BaselineRuns    = @($base.Runs)
    CandidateStatus = $candStatus
    BaselineStatus  = $baseStatus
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
