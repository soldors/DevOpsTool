param(
    [ValidateSet('All', 'Core', 'GLM', 'DeepSeek')][string]$Agent = 'All',
    [ValidateSet('All', '1', '2')][string]$Round = 'All',
    [switch]$RequireReady
)

$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$gate = Join-Path $project 'tasks/night-v14/check-follow-up.ps1'
$lanes = @(
    @{ Agent = 'Core'; Prefix = 'C'; Slug = 'core'; Directory = 'core' }
    @{ Agent = 'GLM'; Prefix = 'G'; Slug = 'glm'; Directory = 'glm-modules' }
    @{ Agent = 'DeepSeek'; Prefix = 'D'; Slug = 'deepseek'; Directory = 'deepseek-ui' }
)
$numbers = switch ($Round) {
    '1' { (1..15) + (31..45) }
    '2' { (16..30) + (46..60) }
    default { 1..60 }
}
$notReady = 0
foreach ($lane in $lanes) {
    if ($Agent -ne 'All' -and $Agent -ne $lane.Agent) { continue }
    $tree = Join-Path $project ".cache/night-v30/$($lane.Directory)"
    if (!(Test-Path -LiteralPath $tree -PathType Container)) {
        Write-Output "$($lane.Agent) · WORKTREE MISSING"
        $notReady += $numbers.Count
        continue
    }
    $head = & git -C $tree rev-parse --short HEAD
    if ($LASTEXITCODE -ne 0) { throw "Cannot read HEAD in $tree" }
    $dirty = @(& git -C $tree status --porcelain)
    if ($LASTEXITCODE -ne 0) { throw "Cannot read worktree status in $tree" }
    $report = "reports/$($lane.Slug)/night-v30"
    $tracked = @(& git -C $tree ls-tree -r --name-only HEAD -- $report)
    if ($LASTEXITCODE -ne 0) { throw "Cannot read committed reports in $tree" }
    $pending = @()
    $ready = 0
    $invalid = 0
    Write-Output "$($lane.Agent) @ $head · dirty entries $($dirty.Count)"
    foreach ($number in $numbers) {
        $task = "$($lane.Prefix)$number"
        if ("$report/$task/RESULT.md" -cnotin $tracked) {
            $pending += $task
            continue
        }
        try {
            & $gate -Queue night-v30 -Agent $lane.Agent -Task $task
            $ready++
        } catch {
            Write-Output "$task GATE FAILED · $($_.Exception.Message)"
            $invalid++
        }
    }
    Write-Output "$($lane.Agent) · ready=$ready pending=$($pending.Count) gate_failed=$invalid"
    if ($pending.Count -gt 0) { Write-Output "Pending $($pending -join ', ')" }
    $notReady += $pending.Count + $invalid
}
if ($RequireReady -and $notReady -gt 0) { exit 1 }
