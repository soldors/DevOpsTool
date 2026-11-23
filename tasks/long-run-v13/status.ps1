param(
    [switch]$RequireComplete,
    [switch]$RequireCheckpoint,
    [string]$Package,
    [ValidateSet('DeepSeek', 'GLM')][string]$Agent,
    [string]$WorktreesRoot
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$worktrees = if ($WorktreesRoot) { $WorktreesRoot } else { Join-Path $root '.cache/long-run-v13' }
$packages = Import-Csv -LiteralPath (Join-Path $PSScriptRoot 'packages.csv')
if ($Agent) { $packages = @($packages | Where-Object Agent -eq $Agent) }
if ($Package) {
    $packages = @($packages | Where-Object Package -eq $Package)
    if (!$packages.Count) { throw "Unknown package $Package" }
}
if ($RequireCheckpoint -and (!$Package -or $RequireComplete)) {
    throw '-RequireCheckpoint requires one -Package and runs separately from -RequireComplete'
}
$stamp = 'v13'
$issues = [System.Collections.Generic.List[string]]::new()
$ownership = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'ownership.json') -Raw | ConvertFrom-Json -AsHashtable

function Read-ProgressCsv([string]$Text, [string]$Id) {
    $parser = [Microsoft.VisualBasic.FileIO.TextFieldParser]::new([System.IO.StringReader]::new($Text))
    $parser.SetDelimiters(',')
    $parser.HasFieldsEnclosedInQuotes = $true
    try {
        if ($parser.EndOfData -or (($parser.ReadFields()) -join ',') -cne 'Round,Status,Commit,Evidence') {
            $issues.Add("$Id invalid CSV header")
            return
        }
        while (!$parser.EndOfData) {
            $line = $parser.LineNumber
            $fields = $parser.ReadFields()
            if ($fields.Count -ne 4 -or @($fields | Where-Object { $_ -match '[\r\n]' }).Count) {
                $issues.Add("$Id malformed CSV record at line $line")
                continue
            }
            [pscustomobject]@{ Round = $fields[0]; Status = $fields[1]; Commit = $fields[2]; Evidence = $fields[3] }
        }
    } catch [Microsoft.VisualBasic.FileIO.MalformedLineException] {
        $issues.Add("$Id malformed CSV near line $($parser.ErrorLineNumber)")
    } finally {
        $parser.Dispose()
    }
}

$rows = foreach ($pkg in $packages) {
    $id = $pkg.Package
    $roundCount = [int]$pkg.End - [int]$pkg.Start + 1
    $tree = Join-Path $worktrees $pkg.Worktree
    if (-not (Test-Path -LiteralPath $tree -PathType Container)) {
        [pscustomobject]@{ Package = $id; State = 'NO_WORKTREE'; Recorded = "0/$roundCount"; Pending = $roundCount; Pass = 0; Partial = 0; Blocked = 0; Unverified = 0; Head = ''; Changed = 0; Dirty = 0 }
        continue
    }

    $issueCount = $issues.Count
    $branch = git -C $tree branch --show-current
    if ($branch -ne $pkg.Branch) { $issues.Add("$id branch $branch, expected $($pkg.Branch)") }
    $head = git -C $tree rev-parse --short HEAD
    $dirty = @(git -C $tree status --porcelain)
    $start = git -C $tree rev-parse --verify --quiet "refs/tags/$stamp-$id-start"
    $end = git -C $tree rev-parse --verify --quiet "refs/tags/$stamp-$id-end"
    $expected = @(([int]$pkg.Start)..([int]$pkg.End) | ForEach-Object { "$($pkg.Prefix)$_" })
    $rangeEnd = if ($end) { $end } else { 'HEAD' }
    $changed = @()
    $records = @()
    $seen = @{}
    $checked = @{}
    $evidenceChecked = @{}
    $roundEvidencePaths = @{}

    if ($start) {
        $previous = if ($pkg.Previous) { "refs/tags/$stamp-$($pkg.Previous)-end" } else { "refs/tags/v13-ui-baseline" }
        $expectedStart = git -C $tree rev-parse --verify --quiet $previous
        if ($end -and $end -eq $start) { $issues.Add("$id start and end point to the same commit") }
        if ($start -ne $expectedStart) { $issues.Add("$id start differs from the prior handoff") }
        git -C $tree merge-base --is-ancestor $start $rangeEnd
        if ($LASTEXITCODE -ne 0) { $issues.Add("$id review range is not descended from start") }
        git -C $tree merge-base --is-ancestor $rangeEnd HEAD
        if ($LASTEXITCODE -ne 0) { $issues.Add("$id end is outside the active branch") }
        $changed = @(git -C $tree diff --name-status --no-renames "$start..$rangeEnd")
        $source = $ownership[$pkg.Agent]
        foreach ($entry in $changed) {
            $file = ($entry -split [char]9, 2)[1]
            if ($file -and $file -cnotmatch $source -and -not $file.StartsWith("$($pkg.Report)/")) {
                $issues.Add("$id path outside ownership: $file")
            }
        }
    } elseif ($end) {
        $issues.Add("$id end exists without start")
    }

    if ($end) {
        foreach ($name in 'PROGRESS.csv', 'FINAL.md', 'INTEGRATION.md') {
            git -C $tree cat-file -e ('{0}:{1}/{2}' -f $end, $pkg.Report, $name) 2>$null
            if ($LASTEXITCODE -ne 0) { $issues.Add("$id missing $name in end commit") }
        }
        $content = @(git -C $tree show ('{0}:{1}/PROGRESS.csv' -f $end, $pkg.Report) 2>$null)
        if ($LASTEXITCODE -eq 0) { $records = @(Read-ProgressCsv ($content -join [Environment]::NewLine) $id) }
    } else {
        $working = Join-Path $tree "$($pkg.Report)/PROGRESS.csv"
        if (Test-Path -LiteralPath $working -PathType Leaf) {
            $records = @(Read-ProgressCsv (Get-Content -LiteralPath $working -Raw -Encoding UTF8) $id)
        }
    }

    if ($end -and $RequireComplete) {
        if ($dirty.Count) { $issues.Add("$id branch has $($dirty.Count) dirty paths") }
        if ($id -in 'V1315','V1316' -and (git -C $tree rev-parse HEAD) -ne $end) {
            $issues.Add("$id final tag differs from branch HEAD")
        }
    }
    if ($RequireCheckpoint) {
        if (!$start) { $issues.Add("$id missing start tag") }
        if (!$records.Count -or ($records.Count % 5)) {
            $issues.Add("$id checkpoint needs a nonempty prefix of complete five-round groups")
        }
        if (!$end) {
            $progress = "$($pkg.Report)/PROGRESS.csv"
            git -C $tree cat-file -e "HEAD:$progress" 2>$null
            $existsInHead = $LASTEXITCODE -eq 0
            $progressDirty = @(git -C $tree status --porcelain -- $progress)
            if (!$existsInHead -or $progressDirty.Count) {
                $issues.Add("$id commit PROGRESS.csv before the checkpoint review")
            }
        }
    }

    $unverified = 0
    $position = 0
    foreach ($record in $records) {
        $round = $record.Round
        if ($position -ge $expected.Count -or $round -cne $expected[$position]) {
            $issues.Add("$id unexpected ledger order for '$round' at row $($position + 1)")
        }
        $position++
        if ($round -cnotin $expected) { $issues.Add("$id unexpected round '$round'"); continue }
        if ($seen.ContainsKey($round)) { $issues.Add("$id duplicate round $round"); continue }
        $seen[$round] = $record
        if ($record.Status -cnotin 'PASS', 'PARTIAL', 'BLOCKED') { $issues.Add("$id $round invalid status"); continue }
        if ($record.Status -ne 'PASS') { $unverified++ }
        $path = $null
        if ($record.Evidence -cmatch '^(SOURCE|BUILD|INJECT|LOOPBACK|SIM_DPI|LOCAL|TARGET)\|((?:checks|shots)/[^|]+)\|([^|]+)$') {
            $path = $Matches[2]
            $note = $Matches[3]
            if ($path -match '[\\:]|(?:^|/)\.{1,2}(?:/|$)|//' -or $path.EndsWith('/') -or [string]::IsNullOrWhiteSpace($note)) {
                $issues.Add("$id $round invalid evidence path or note")
                $path = $null
            }
            if ($record.Status -eq 'PASS' -and $note -cmatch '^(PARTIAL|BLOCKED)(?:\b|\s)') {
                $issues.Add("$id $round PASS conflicts with its evidence classification")
            }
        } else {
            $issues.Add("$id $round evidence must include layer, artifact path and outcome")
        }
        $sha = $record.Commit
        if ($sha -notmatch '^[0-9a-f]{7,40}$') { $issues.Add("$id $round missing or invalid checkpoint SHA"); continue }
        if (-not $checked.ContainsKey($sha)) {
            $full = git -C $tree rev-parse --verify --quiet "$sha^{commit}"
            $valid = $false
            if ($start -and $full -and $full -ne $start) {
                git -C $tree merge-base --is-ancestor $start $full
                if ($LASTEXITCODE -eq 0) {
                    git -C $tree merge-base --is-ancestor $full $rangeEnd
                    $valid = $LASTEXITCODE -eq 0
                }
            }
            $checked[$sha] = if ($valid) { $full } else { $null }
        }
        if (-not $checked[$sha]) {
            $issues.Add("$id $round checkpoint outside package: $sha")
        } elseif ($path) {
            $object = '{0}:{1}/{2}' -f $checked[$sha], $pkg.Report, $path
            if (!$evidenceChecked.ContainsKey($object)) {
                $evidenceChecked[$object] = (git -C $tree cat-file -t $object 2>$null) -eq 'blob'
            }
            if ($evidenceChecked[$object]) {
                $roundEvidencePaths[$round] = "$($pkg.Report)/$path"
            } else {
                $issues.Add("$id $round artifact missing at checkpoint: $path")
            }
        }
    }

    $missing = @($expected | Where-Object { -not $seen.ContainsKey($_) })
    if ($end -and $missing.Count) { $issues.Add("$id missing rounds: $($missing -join ', ')") }
    if ($end -or $RequireCheckpoint) {
        $priorCheckpoint = $null
        for ($offset = 0; $offset -lt $roundCount; $offset += 5) {
            $group = @($expected[$offset..($offset+4)])
            if (@($group | Where-Object { !$seen.ContainsKey($_) }).Count) { continue }
            $checkpoint = @($group | ForEach-Object { $checked[$seen[$_].Commit] } | Sort-Object -Unique)
            if ($checkpoint.Count -ne 1 -or !$checkpoint[0]) {
                $issues.Add("$id $($group[0])-$($group[-1]) needs one valid evidence commit for its five rounds")
                continue
            }
            $full = $checkpoint[0]
            $paths = @(git -C $tree -c core.quotePath=false diff-tree --no-commit-id --name-only --diff-filter=AM -r $full)
            $citedChanges = @($group | ForEach-Object { $roundEvidencePaths[$_] } | Where-Object { $_ -and $_ -cin $paths })
            if (!$citedChanges.Count) {
                $issues.Add("$id $($group[0])-$($group[-1]) checkpoint must add or modify a cited evidence file")
            }
            if ($priorCheckpoint) {
                git -C $tree merge-base --is-ancestor $priorCheckpoint $full
                if ($LASTEXITCODE -ne 0 -or $priorCheckpoint -eq $full) {
                    $issues.Add("$id $($group[0])-$($group[-1]) checkpoint must follow the previous group")
                }
            }
            $priorCheckpoint = $full
        }
    }
    $state = if ($issues.Count -gt $issueCount) {
        'REVIEW_GAP'
    } elseif ($end -and $unverified) {
        'READY_WITH_OPEN_ITEMS'
    } elseif ($end) {
        'READY_FOR_REVIEW'
    } elseif ($start) {
        'IN_PROGRESS'
    } else {
        'QUEUED'
    }
    [pscustomobject]@{
        Package = $id
        State = $state
        Recorded = "$($seen.Count)/$roundCount"
        Pending = $missing.Count
        Pass = @($seen.Values | Where-Object Status -eq 'PASS').Count
        Partial = @($seen.Values | Where-Object Status -eq 'PARTIAL').Count
        Blocked = @($seen.Values | Where-Object Status -eq 'BLOCKED').Count
        Unverified = $unverified
        Head = $head
        Changed = $changed.Count
        Dirty = $dirty.Count
    }
}
$rows | Format-Table Package,State,Recorded,Pending,Pass,Partial,Blocked,Head,Changed,Dirty -AutoSize
if ($RequireComplete -and @($rows | Where-Object State -notin 'READY_FOR_REVIEW','READY_WITH_OPEN_ITEMS').Count) {
    $issues.Add('One or more packages are not ready for review')
}
$issues | ForEach-Object { Write-Warning $_ }

if ($RequireCheckpoint -and @($rows | Where-Object State -notin 'IN_PROGRESS','READY_FOR_REVIEW','READY_WITH_OPEN_ITEMS').Count) {
    $issues.Add('Package has no checkpoint ready for review')
    Write-Warning 'Package has no checkpoint ready for review'
}

if (($RequireComplete -or $RequireCheckpoint) -and $issues.Count) { exit 1 }
