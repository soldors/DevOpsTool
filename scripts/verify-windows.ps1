<#
.SYNOPSIS
OpsTool HY4 Windows regression gate + build acceptance. Parameterized entry
that runs the same toolchain against two independent worktrees and reconciles
per-test status. Product code and UI test assertions are never modified.

.EXAMPLE
pwsh -NoProfile -File scripts/verify-windows.ps1 -Mode quick `
  -Tree . -CandidateSha f47561e0859496d959a83ebae748309044d149aa `
  -BaselineTree . -OutputDir artifacts/hy4/run1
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
    [switch]$SkipDesktop
)

$ErrorActionPreference = 'Stop'
$libPath = Join-Path $PSScriptRoot 'verify/lib.ps1'
. $libPath

function Fail-Input { param([string]$m) Write-Hy4 "BAD_INPUT: $m"; exit $script:HY4_EXIT.BAD_INPUT }

# ---- Resolve paths (absolute; no hard-coded install/user dirs) -------------
$Tree = (Resolve-Path -LiteralPath $Tree -ErrorAction SilentlyContinue).Path
if (-not $Tree) { Fail-Input "Tree not found: $Tree" }
if ($BaselineTree -eq '') { $BaselineTree = $Tree }
else {
    $BaselineTree = (Resolve-Path -LiteralPath $BaselineTree -ErrorAction SilentlyContinue).Path
    if (-not $BaselineTree) { Fail-Input "BaselineTree not found: $BaselineTree" }
}
if ($BaselineSha -eq '') { $BaselineSha = $CandidateSha }
$outRoot = (Resolve-Path -LiteralPath (Split-Path -Parent $OutputDir) -ErrorAction SilentlyContinue).Path
if (-not $outRoot) { New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null; $outRoot = (Resolve-Path $OutputDir).Path }
$outDir = Join-Path $outRoot (Split-Path -Leaf $OutputDir)
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

# ---- Verify HEAD matches expected labels ----------------------------------
$candCheck = Test-TreeMatches -Tree $Tree -ExpectedSha $CandidateSha
if (-not $candCheck.Ok) { Fail-Input "Candidate HEAD $($candCheck.Head) != expected $CandidateSha" }
$baseCheck = Test-TreeMatches -Tree $BaselineTree -ExpectedSha $BaselineSha
if (-not $baseCheck.Ok) { Fail-Input "Baseline HEAD $($baseCheck.Head) != expected $BaselineSha" }
Write-Hy4 "candidate HEAD=$($candCheck.ShortHead)  baseline HEAD=$($baseCheck.ShortHead)"

# ---- Environment fingerprints (both sides) -------------------------------
$candEnv = Get-EnvFingerprint -Tree $Tree -Render $Render -GoExe $GoExe
$baseEnv = Get-EnvFingerprint -Tree $BaselineTree -Render $Render -GoExe $GoExe
if ($candEnv.Desktop.State -in @('headless','no-shell') -and -not $SkipDesktop) {
    Write-Hy4 "WARN desktop state=$($candEnv.Desktop.State); native UI results will be scoped"
}

# ---- Test selection -------------------------------------------------------
function Get-TestsForMode {
    param([string]$Root, [string]$Md)
    Push-Location -LiteralPath $Root
    try {
        $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
        $all = @(& $GoExe test -list '^Test' ./cmd/opstool 2>$null | Where-Object { $_ -match '^Test' })
        $ErrorActionPreference = $old
    } finally { Pop-Location }
    $problem = @('TestReviewSQLShowsCurrentTabAfterAddingMany','TestV34UIAObjectDetailLabel',
                 'TestV4ExpandableRowTogglesOnClickAndDoubleClick')
    if ($Md -eq 'full') { return @($all | Sort-Object -Unique) }
    # quick: Core internal packages handled separately + representative UI set
    $representative = @()
    foreach ($t in $problem) { if ($all -contains $t) { $representative += $t } }
    # add a small deterministic sample of UI tests around smoke/native paths
    $sample = @($all | Where-Object { $_ -match 'Smoke|Native|Query|Tab|Result|Hit|Wind' } | Select-Object -First 12)
    foreach ($t in $sample) { if ($representative -notcontains $t) { $representative += $t } }
    return @($representative | Sort-Object -Unique)
}

if ($Tests.Count -gt 0) {
    $selected = @($Tests | Sort-Object -Unique)
    Write-Hy4 "using explicit test selection ($($selected.Count))"
} else {
    $selected = Get-TestsForMode -Root $Tree -Md $Mode
    Write-Hy4 "selected $($selected.Count) tests for mode=$Mode"
}
Write-Hy4 ("desktop candidate=" + $candEnv.Desktop.State + " baseline=" + $baseEnv.Desktop.State)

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
            TimedOut=$r.TimedOut; Infra=$r.Infra; Log=$r.LogPath
        }
        Write-Hy4 ("$Label chunk $ci/$($chunks.Count): " + (@($r.Status.Values | Group-Object | ForEach-Object { "$($_.Name)=$($_.Count)" }) -join ' '))
    }
    return [pscustomobject]@{ Status=$statusMap; Runs=@($runs); DataDir=$dataDir }
}

$cand = Invoke-Side -Root $Tree -Label 'candidate' -Names $selected
$base = Invoke-Side -Root $BaselineTree -Label 'baseline' -Names $selected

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

# ---- Reconcile ------------------------------------------------------------
$recon = New-ReconcileReport -Candidate $cand.Status -Baseline $base.Status -AllTests $selected

$report = [pscustomobject]@{
    Tool            = 'hy4-windows-verification'
    Version         = $script:HY4_VERSION
    GeneratedAt     = (Get-Date).ToString('o')
    Mode            = $Mode
    Render          = $Render
    Candidate       = [pscustomobject]@{ Head=$candCheck.Head; Short=$candCheck.ShortHead; Tree=$Tree; Env=$candEnv }
    Baseline        = [pscustomobject]@{ Head=$baseCheck.Head; Short=$baseCheck.ShortHead; Tree=$BaselineTree; Env=$baseEnv }
    Selection       = [pscustomobject]@{ Mode=$Mode; Explicit=($Tests.Count -gt 0); Count=$selected.Count; Tests=@($selected) }
    CandidateRuns   = @($cand.Runs)
    BaselineRuns    = @($base.Runs)
    CandidateStatus = $cand.Status
    BaselineStatus  = $base.Status
    CoreInternal    = if ($coreCand) { [pscustomobject]@{ Candidate=$coreCand; Baseline=$coreBase } } else { $null }
    Vet             = if ($vetCand) { [pscustomobject]@{ Candidate=$vetCand; Baseline=$vetBase } } else { $null }
    Build           = $null
    Reconcile       = $recon
    Unverified      = @()
}
$reportPath = Join-Path $outDir 'report.json'
[System.IO.File]::WriteAllText($reportPath, ($report | ConvertTo-Json -Depth 12))

Write-Hy4 "REPORT $reportPath"
Write-Hy4 ("reconcile: commonFail={0} commonHang={1} candOnly={2} baseOnly={3} notRun={4}" -f `
    @($recon.CommonFailures).Count, @($recon.CommonHangs).Count, @($recon.CandidateOnly).Count, `
    @($recon.BaselineOnly).Count, @($recon.NotRun).Count)

# Full-profile stage completeness: report missing stages explicitly.
if ($Mode -eq 'full' -and -not $IncludeBuild) {
    $report.Unverified += 'build-acceptance (full profile expects -IncludeBuild; not run this invocation)'
}
[System.IO.File]::WriteAllText($reportPath, ($report | ConvertTo-Json -Depth 12))

if (@($recon.CandidateOnly).Count -gt 0) { exit $script:HY4_EXIT.CANDIDATE }
$anyBad = @($cand.Status.Values | Where-Object { $_ -in @('fail','hang','interrupted','infra','not_run') }).Count
if ($coreCand -and ($coreCand.ExitCode -ne 0 -or $coreCand.TimedOut)) { $anyBad++ }
if ($vetCand -and ($vetCand.ExitCode -ne 0 -or $vetCand.TimedOut)) { $anyBad++ }
if ($anyBad -gt 0) { exit $script:HY4_EXIT.FAIL }
exit $script:HY4_EXIT.PASS
