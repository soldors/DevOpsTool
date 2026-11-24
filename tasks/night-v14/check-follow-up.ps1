param(
    [Parameter(Mandatory)][ValidateSet('DeepSeek', 'GLM', 'Core')][string]$Agent,
    [Parameter(Mandatory)][ValidatePattern('^[DGC](?:[1-9]|[1-5][0-9]|60)$')][string]$Task,
    [string]$WorktreesRoot,
    [ValidateSet('night-v14', 'night-v15', 'night-v16', 'night-v17', 'night-v30', 'day-v18', 'day-v19', 'day-v20', 'day-v21', 'day-v22', 'day-v23', 'day-v24', 'day-v25', 'day-v26', 'day-v27', 'day-v28', 'day-v29')][string]$Queue = 'night-v14'
)

$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
if (!$WorktreesRoot) { $WorktreesRoot = Join-Path $project ".cache/$Queue" }
if ($Agent -eq 'Core' -and $Queue -notin 'day-v20', 'day-v27', 'night-v30') {
    throw "Core does not have a lane in $Queue."
}
if ($Queue -eq 'day-v27' -and $Agent -ne 'Core') {
    throw "$Agent does not have a lane in $Queue."
}
if ($Queue -in 'day-v23', 'day-v24', 'day-v26', 'day-v28' -and $Agent -ne 'DeepSeek') {
    throw "$Agent does not have a lane in $Queue."
}
if ($Queue -eq 'day-v29' -and $Agent -ne 'GLM') {
    throw "$Agent does not have a lane in $Queue."
}
$lane = if ($Agent -eq 'DeepSeek') {
    @{ Prefix = 'D'; Slug = 'deepseek'; Tree = 'deepseek-ui' }
} elseif ($Agent -eq 'GLM') {
    @{ Prefix = 'G'; Slug = 'glm'; Tree = 'glm-modules' }
} else {
    @{ Prefix = 'C'; Slug = 'core'; Tree = 'core' }
}
if (!$Task.StartsWith($lane.Prefix, [StringComparison]::Ordinal)) {
    throw "Task $Task does not belong to $Agent."
}
$taskLimit = if ($Queue -eq 'night-v30') {
    60
} elseif ($Queue -in 'day-v28', 'day-v29') {
    40
} elseif ($Queue -in 'night-v14', 'night-v15', 'night-v16') {
    6
} else {
    10
}
if ([int]$Task.Substring(1) -gt $taskLimit) {
    throw "Task $Task is outside the $taskLimit-item scope of $Queue."
}
$tree = Join-Path $WorktreesRoot $lane.Tree
function Invoke-ProjectGit([string[]]$Arguments) {
    $result = & git -C $tree @Arguments
    if ($LASTEXITCODE -ne 0) { throw "git $($Arguments[0]) failed in $tree." }
    $result
}

$branch = Invoke-ProjectGit @('branch', '--show-current')
if ($branch -cne "$Queue-$($lane.Slug)") { throw "Wrong branch: $branch." }
$baseTag = if ($Queue -eq 'day-v28') {
    'day-v28-expanded-base'
} elseif ($Queue -eq 'night-v30') {
    'night-v30-follow-up-base'
} elseif ($Agent -eq 'Core' -or ($Agent -eq 'GLM' -and $Queue -eq 'day-v22')) {
    "$Queue-$($lane.Slug)-follow-up-base"
} else {
    "$Queue-follow-up-base"
}
$base = Invoke-ProjectGit @('rev-parse', '--verify', "refs/tags/${baseTag}^{commit}")
Invoke-ProjectGit @('merge-base', '--is-ancestor', $base, 'HEAD')

$ownershipRules = if ($Queue -eq 'night-v14') { 'tasks/long-run-v14/ownership.json' } else { "tasks/$Queue/ownership.json" }
$ownershipPath = Join-Path $project $ownershipRules
$source = (Get-Content -LiteralPath $ownershipPath -Raw | ConvertFrom-Json -AsHashtable)[$Agent]
$report = "reports/$($lane.Slug)/$Queue"
foreach ($path in (Invoke-ProjectGit @('-c', 'core.quotePath=false', 'diff', '--name-only', '--no-renames', "$base..HEAD"))) {
    if ($path -cnotmatch $source -and !$path.StartsWith("$report/", [StringComparison]::Ordinal)) {
        throw "Path outside ownership: $path."
    }
}

$folder = "$report/$Task"
$resultPath = "$folder/RESULT.md"
$dirty = @(Invoke-ProjectGit @('status', '--porcelain', '--', $folder))
if ($dirty.Count) { throw "Commit the current $Task result and evidence first." }
$checkpoint = Invoke-ProjectGit @('log', '-1', '--format=%H', "$base..HEAD", '--', $resultPath)
if (!$checkpoint) { throw "Missing a committed $resultPath." }

$paths = @(Invoke-ProjectGit @('-c', 'core.quotePath=false', 'diff-tree', '--no-commit-id', '--name-only', '--no-renames', '-r', $checkpoint))
if (@($paths | Where-Object { $_.StartsWith("$report/", [StringComparison]::Ordinal) -and !$_.StartsWith("$folder/", [StringComparison]::Ordinal) }).Count) {
    throw "Task $Task requires an independent checkpoint."
}
$lines = @(Invoke-ProjectGit @('show', "$($checkpoint):$resultPath"))
$states = @($lines | Where-Object { $_ -cmatch '^Status: (PASS|PARTIAL|BLOCKED)$' })
if ($states.Count -ne 1) { throw 'RESULT.md must contain one Status line.' }
$citations = @($lines | Where-Object { $_.StartsWith('Evidence:', [StringComparison]::Ordinal) })
if (!$citations.Count) { throw 'RESULT.md must cite actual evidence.' }
$changedEvidence = $false
foreach ($line in $citations) {
    if ($line -cnotmatch '^Evidence: (SOURCE|BUILD|INJECT|LOOPBACK|SIM_DPI|LOCAL|TARGET)\|((?:checks|shots)/[^|\\:]+)$') {
        throw "Invalid evidence format: $line."
    }
    $relative = $Matches[2]
    if ($relative -match '(?:^|/)\.{1,2}(?:/|$)|//' -or $relative.EndsWith('/')) {
        throw "Invalid evidence path: $relative."
    }
    $artifact = "$folder/$relative"
    if ((Invoke-ProjectGit @('cat-file', '-t', "$($checkpoint):$artifact")) -cne 'blob') {
        throw "Evidence must be a file: $artifact."
    }
    if ($artifact -cin $paths) { $changedEvidence = $true }
}
if (!$changedEvidence) { throw 'The checkpoint must add or update a cited evidence file.' }

Write-Output "$Task READY · $($states[0]) · $checkpoint"
