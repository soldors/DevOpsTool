$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$worktrees = Join-Path $root '.cache/long-run-v6'
$packages = Import-Csv -LiteralPath (Join-Path $PSScriptRoot 'packages.csv')
$stamp = 'v6'
$issues = [System.Collections.Generic.List[string]]::new()

$rows = foreach ($pkg in $packages) {
    $id = $pkg.Package
    $tree = Join-Path $worktrees $pkg.Worktree
    if (-not (Test-Path -LiteralPath $tree -PathType Container)) {
        [pscustomobject]@{ Package = $id; State = 'NO_WORKTREE'; Recorded = '0/30'; Pending = 30; Unverified = 0; Head = ''; Changed = 0; Dirty = 0 }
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

    if ($start) {
        $previous = if ($pkg.Previous) { "refs/tags/$stamp-$($pkg.Previous)-end" } else { "refs/heads/v6-ui-baseline" }
        $expectedStart = git -C $tree rev-parse --verify --quiet $previous
        if ($start -ne $expectedStart) { $issues.Add("$id start differs from the prior handoff") }
        git -C $tree merge-base --is-ancestor $start $rangeEnd
        if ($LASTEXITCODE -ne 0) { $issues.Add("$id review range is not descended from start") }
        git -C $tree merge-base --is-ancestor $rangeEnd HEAD
        if ($LASTEXITCODE -ne 0) { $issues.Add("$id end is outside the active branch") }
        $changed = @(git -C $tree diff --name-status --no-renames "$start...$rangeEnd")
        $source = if ($pkg.Agent -eq 'DeepSeek') {
            '^(cmd/opstool/(chrome|draw|font|hover|icons|icon_antialias|layout|live_catalog|native|paint_buffer|paint_grid|paint_inspector|paint_shell|paint_sql|result_cell|theme|topbar_menu|workbench|ui_followup_sql_rowcopy)_windows\.go|cmd/opstool/(ui_v6_(sql|shell|a11y)_[^/]+|(ui_followup_sql_rowcopy|window_chrome|topbar|smoothing|paint_buffer|ui_night_sql_status)_windows_test)\.go|internal/editor/editor_windows\.go)$'
        } else {
            '^cmd/opstool/((api_ops|api_auth|api_env|api_live|conn_dialog|live_connection|paint_api|paint_ssh|paint_modules|paint_modules_impl|ssh_ops|ssh_live|ssh_live_ui|ui_v4_modules_api_nav|ui_v4_modules_metrics|ui_v5_modules_assets|ui_followup_audit)_windows\.go|(ui_v4_modules_[^/]+|ui_v5_modules[^/]*|ui_night_modules_[^/]+|ui_followup_audit)_windows_test\.go|ui_v6_modules_[^/]+\.go)$'
        }
        foreach ($entry in $changed) {
            $file = ($entry -split [char]9, 2)[1]
            if ($file -and $file -notmatch $source -and -not $file.StartsWith("$($pkg.Report)/")) {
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
        if ($LASTEXITCODE -eq 0) { $records = @($content | ConvertFrom-Csv) }
    } else {
        $working = Join-Path $tree "$($pkg.Report)/PROGRESS.csv"
        if (Test-Path -LiteralPath $working -PathType Leaf) {
            $records = @(Import-Csv -LiteralPath $working)
        }
    }

    $unverified = 0
    foreach ($record in $records) {
        $round = $record.Round
        if ($round -cmatch '^\d+$') { $round = "$($pkg.Prefix)$round" }
        if ($round -cnotin $expected) { $issues.Add("$id unexpected round '$round'"); continue }
        if ($seen.ContainsKey($round)) { $issues.Add("$id duplicate round $round"); continue }
        $seen[$round] = $record
        if ($record.Status -cnotin 'PASS', 'PARTIAL', 'BLOCKED') { $issues.Add("$id $round invalid status"); continue }
        if ($record.Status -ne 'PASS') { $unverified++ }
        if (-not $record.Evidence) { $issues.Add("$id $round missing evidence") }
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
        if (-not $checked[$sha]) { $issues.Add("$id $round checkpoint outside package: $sha") }
    }

    $missing = @($expected | Where-Object { -not $seen.ContainsKey($_) })
    if ($end -and $missing.Count) { $issues.Add("$id missing rounds: $($missing -join ', ')") }
    if ($end -and @($checked.Values | Where-Object { $_ } | Sort-Object -Unique).Count -lt 6) {
        $issues.Add("$id fewer than six reviewable checkpoints")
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
        Recorded = "$($seen.Count)/30"
        Pending = $missing.Count
        Unverified = $unverified
        Head = $head
        Changed = $changed.Count
        Dirty = $dirty.Count
    }
}
$rows | Format-Table -AutoSize
$issues | ForEach-Object { Write-Warning $_ }
