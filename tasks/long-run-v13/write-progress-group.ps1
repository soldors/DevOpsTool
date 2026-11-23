param(
    [Parameter(Mandatory)][string]$Package,
    [Parameter(Mandatory)][string]$Results,
    [string]$WorktreesRoot
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$worktrees = if ($WorktreesRoot) { $WorktreesRoot } else { Join-Path $root '.cache/long-run-v13' }
$pkg = Import-Csv -LiteralPath (Join-Path $PSScriptRoot 'packages.csv') | Where-Object Package -eq $Package
if (!$pkg) { throw "Unknown package $Package" }
$tree = Join-Path $worktrees $pkg.Worktree
if (!(Test-Path -LiteralPath $tree -PathType Container)) { throw "Missing worktree $tree" }
$branch = git -C $tree branch --show-current
if ($LASTEXITCODE -ne 0 -or $branch -cne $pkg.Branch) { throw "Expected branch $($pkg.Branch)" }

$start = git -C $tree rev-parse --verify --quiet "refs/tags/v13-$($pkg.Package)-start^{commit}"
if ($LASTEXITCODE -ne 0) { throw "Create the v13-$($pkg.Package)-start tag first" }
$previous = if ($pkg.Previous) { "v13-$($pkg.Previous)-end" } else { 'v13-ui-baseline' }
$expected = git -C $tree rev-parse --verify --quiet "refs/tags/$previous^{commit}"
if ($LASTEXITCODE -ne 0 -or $expected -ne $start) { throw "Package start must match $previous" }
$sealed = git -C $tree rev-parse --verify --quiet "refs/tags/v13-$($pkg.Package)-end^{commit}"
if ($sealed) { throw 'Package is already sealed' }
$head = git -C $tree rev-parse HEAD
if ($LASTEXITCODE -ne 0 -or $head -eq $start) { throw 'Commit this group evidence before generating rows' }
git -C $tree merge-base --is-ancestor $start $head
if ($LASTEXITCODE -ne 0) { throw 'Evidence commit is outside the package history' }

$ledgerRelative = "$($pkg.Report)/PROGRESS.csv"
$ledger = Join-Path $tree $ledgerRelative
$dirty = @(git -C $tree status --porcelain -- $ledgerRelative)
if ($LASTEXITCODE -ne 0 -or $dirty.Count) { throw 'Commit or reconcile the current ledger first' }
$existing = @()
if (Test-Path -LiteralPath $ledger -PathType Leaf) {
    $existing = @(Import-Csv -LiteralPath $ledger -Encoding UTF8)
    if (!$existing.Count -or (($existing[0].PSObject.Properties.Name) -join ',') -cne 'Round,Status,Commit,Evidence') {
        throw 'Unexpected existing ledger schema'
    }
}
$first = [int]$pkg.Start + $existing.Count
if (($existing.Count % 5) -or $first+4 -gt [int]$pkg.End) { throw 'Existing ledger does not leave room for a complete group' }
for ($i = 0; $i -lt $existing.Count; $i++) {
    if ($existing[$i].Round -cne "$($pkg.Prefix)$([int]$pkg.Start + $i)" -or $existing[$i].Commit -notmatch '^[0-9a-f]{7,40}$') {
        throw 'Existing ledger has an invalid round or evidence SHA'
    }
    if ($head.StartsWith($existing[$i].Commit,[StringComparison]::OrdinalIgnoreCase)) { throw 'This evidence commit is already in the ledger' }
}

$inputRows = @(Get-Content -LiteralPath $Results -Encoding UTF8 -Raw | ConvertFrom-Json)
if ($inputRows.Count -ne 5) { throw 'Provide exactly five result objects in round order' }
$changed = @(git -C $tree -c core.quotePath=false diff-tree --no-commit-id --name-only --diff-filter=AM -r $head)
$hasChangedEvidence = $false
$newRows = for ($i = 0; $i -lt $inputRows.Count; $i++) {
    $entry = $inputRows[$i]
    $round = "$($pkg.Prefix)$($first + $i)"
    $status = $entry.Status
    $evidence = $entry.Evidence
    if ($status -cnotin 'PASS','PARTIAL','BLOCKED') { throw "$round has an invalid status" }
    if ($evidence -cmatch '^(SOURCE|BUILD|INJECT|LOOPBACK|SIM_DPI|LOCAL|TARGET)\|((?:checks|shots)/[^|\r\n]+)\|([^|\r\n]+)$') {
        $path = $Matches[2]
        $note = $Matches[3]
    } else {
        throw "$round evidence must be layer|artifact path|outcome"
    }
    if ($path -match '[\\:]|(?:^|/)\.{1,2}(?:/|$)|//' -or $path.EndsWith('/') -or [string]::IsNullOrWhiteSpace($note)) {
        throw "$round has an invalid artifact path or outcome"
    }
    if ($status -eq 'PASS' -and $note -cmatch '^(PARTIAL|BLOCKED)(?:\b|\s)') {
        throw "$round PASS conflicts with its evidence classification"
    }
    $artifact = "$($pkg.Report)/$path"
    $object = '{0}:{1}' -f $head, $artifact
    if ((git -C $tree cat-file -t $object 2>$null) -ne 'blob') { throw "$round evidence not found in HEAD: $path" }
    if ($artifact -cin $changed) { $hasChangedEvidence = $true }
    [pscustomobject]@{ Round = $round; Status = $status; Commit = $head; Evidence = $evidence }
}
if (!$hasChangedEvidence) { throw 'HEAD must add or modify an artifact referenced by this group' }

$csv = @($existing + $newRows | ConvertTo-Csv -NoTypeInformation)
$temp = Join-Path (Split-Path -Parent $ledger) ('.v13-ledger-' + [guid]::NewGuid().ToString('N'))
try {
    [IO.File]::WriteAllLines($temp, [string[]]$csv, [Text.UTF8Encoding]::new($false))
    [IO.File]::Move($temp, $ledger, $true)
} finally {
    if ([IO.File]::Exists($temp)) { [IO.File]::Delete($temp) }
}
Write-Output "$($pkg.Package) appended $($newRows[0].Round)–$($newRows[-1].Round) at $head. Commit PROGRESS.csv and run -RequireCheckpoint."
