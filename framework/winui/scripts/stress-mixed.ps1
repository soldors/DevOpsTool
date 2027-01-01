param(
    [double]$Minutes = 30,
    [ValidateSet('amd64', '386', 'all')]
    [string]$Arch = 'all',
    [string]$OutDir = '',
    [string]$GoExe = 'go',
    [switch]$ValidateOnly,
    [string]$ValidateDir = ''
)
# Compatible with Windows PowerShell 5.1 (Win7 SP1+) and PowerShell 7+.
# Streams raw logs and JSONL/CSV without loading full-duration logs into memory.
$ErrorActionPreference = 'Stop'

function Write-P34Utf8File {
    param([string]$Path, [string]$Content)
    $enc = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($Path, $Content, $enc)
}

function Test-P34RawSamples {
    param([string]$RawPath, [string]$JsonlPath)
    $rows = [System.IO.File]::OpenText($JsonlPath)
    try {
        foreach ($line in [System.IO.File]::ReadLines($RawPath)) {
            if ($line.StartsWith('P34SAMPLE ') -and $line.Substring(10) -cne $rows.ReadLine()) {
                throw 'Sample contents do not match the raw log'
            }
        }
        if ($null -ne $rows.ReadLine()) { throw 'Unexpected extra JSONL record' }
    } finally {
        $rows.Dispose()
    }
}

function Test-P34Artifacts {
    param([string]$Dir, [string]$Arch)

    if ($Arch -ne 'amd64' -and $Arch -ne '386') {
        throw "Invalid architecture to validate: $Arch"
    }
    $rawPath = Join-Path $Dir "raw-$Arch.log"
    $jsonlPath = Join-Path $Dir "samples-$Arch.jsonl"
    $sumPath = Join-Path $Dir "summary-$Arch.json"
    foreach ($p in @($rawPath, $jsonlPath, $sumPath)) {
        if (!(Test-Path -LiteralPath $p -PathType Leaf)) {
            throw "Missing required artifact: $p"
        }
        if ((Get-Item -LiteralPath $p).Length -eq 0) {
            throw "Empty artifact file: $p"
        }
    }

    $sum = Get-Content -LiteralPath $sumPath -Raw -Encoding UTF8 | ConvertFrom-Json
    if ($null -eq $sum -or $sum.arch -ne $Arch) {
        throw "Summary arch mismatch: got '$($sum.arch)' expected '$Arch'"
    }
    foreach ($req in @('baseline', 'peak', 'final', 'post_run', 'net', 'complete', 'requested_minutes', 'effective_ns', 'effective_seconds', 'target_ns', 'completed_rounds', 'min_rounds', 'samples', 'max_sample_gap_ms', 'minute_records', 'reclaims', 'memory_status', 'memory_note')) {
        if ($sum.PSObject.Properties.Name -notcontains $req) {
            throw "Summary missing field: $req"
        }
    }
    if ($sum.PSObject.Properties.Name -notcontains 'process_exit_code' -or $null -eq $sum.process_exit_code -or [int]$sum.process_exit_code -ne 0) {
        throw "Process exit code missing or non-zero: $($sum.process_exit_code)"
    }
    if ($sum.PSObject.Properties.Name -notcontains 'timed_out' -or [bool]$sum.timed_out) {
        throw "Outer run timed out flag set"
    }
    if ([double]$sum.wall_seconds -lt [double]$sum.effective_seconds -or [double]$sum.wall_seconds -le 0) {
        throw "wall_seconds ($($sum.wall_seconds)) shorter than effective_seconds ($($sum.effective_seconds))"
    }
    if (![bool]$sum.complete) {
        throw "Summary complete flag is false"
    }

    # Stream raw log line by line; retain only counters and single summary line.
    $passCount = 0
    $failFound = $false
    $skipFound = $false
    $noTestsFound = $false
    $panicFound = $false
    $errTokenFound = $false
    $passLineFound = $false
    $okPkgFound = $false
    $rawSampleCount = 0
    $rawSumCount = 0
    $rawSumObj = $null
    foreach ($line in [System.IO.File]::ReadLines($rawPath)) {
        if ($line.StartsWith('P34SAMPLE ')) {
            $rawSampleCount++
        }
        elseif ($line.StartsWith('P34SUMMARY ')) {
            $rawSumCount++
            $rawSumObj = $line.Substring(11) | ConvertFrom-Json
        }
        elseif ($line.Contains('_ERROR')) {
            if ($line.StartsWith('P34SAMPLE_ERROR') -or $line.StartsWith('P34SUMMARY_ERROR')) { $errTokenFound = $true }
        }
        if ($line -match '^--- PASS: TestP34MixedResources \(') { $passCount++ }
        if ($line.StartsWith('--- FAIL:') -or $line -match '^FAIL(\s|$)') { $failFound = $true }
        if ($line.Contains('--- SKIP: TestP34MixedResources')) { $skipFound = $true }
        if ($line.Contains('no tests to run')) { $noTestsFound = $true }
        if ($line.Contains('panic:')) { $panicFound = $true }
        if ($line.Trim() -eq 'PASS') { $passLineFound = $true }
        if ($line.StartsWith('ok') -and $line.Length -gt 3 -and $line[2] -eq ' ' -and $line[3] -eq ' ') { $okPkgFound = $true }
    }
    if ($passCount -ne 1) { throw "Expected exactly one PASS for TestP34MixedResources, found $passCount (no matching test or partial run)" }
    if ($failFound -or $skipFound -or $noTestsFound -or $panicFound -or $errTokenFound) {
        throw "Raw log contains failure/skip/no-tests/panic/error markers (fail=$failFound skip=$skipFound noTests=$noTestsFound panic=$panicFound errTok=$errTokenFound)"
    }
    if (!$passLineFound -or !$okPkgFound) {
        throw "Raw log truncated or missing package PASS/ok trailer (PASS=$passLineFound ok=$okPkgFound)"
    }
    if ($rawSumCount -ne 1 -or $null -eq $rawSumObj) {
        throw "Expected exactly one P34SUMMARY record in raw log, found $rawSumCount"
    }

    # Cross-check summary JSON against Go-emitted summary line to catch file tampering.
    Test-P34RawSamples -RawPath $rawPath -JsonlPath $jsonlPath
    if ($rawSumObj.arch -ne $Arch -or [double]$sum.requested_minutes -ne [double]$rawSumObj.requested_minutes -or
        [int]$sum.samples -ne [int]$rawSumObj.samples -or [int]$sum.completed_rounds -ne [int]$rawSumObj.completed_rounds -or
        [long]$sum.effective_ns -ne [long]$rawSumObj.effective_ns -or [int]$sum.baseline.gdi -ne [int]$rawSumObj.baseline.gdi -or
        [int]$sum.final.gdi -ne [int]$rawSumObj.final.gdi -or [bool]$sum.complete -ne [bool]$rawSumObj.complete) {
        throw "Summary JSON disagrees with raw log P34SUMMARY (tampered or mismatched files)"
    }
    if ($rawSampleCount -ne [int]$sum.samples) {
        throw "P34SAMPLE line count in raw log ($rawSampleCount) != summary samples ($($sum.samples))"
    }

    # Stream JSONL samples; verify per-row counters and compute aggregates incrementally.
    $lineCount = 0
    $prevRel = [long]0
    $havePrev = $false
    $stages = @{}
    $baseCount = 0
    $finalCount = 0
    $postCount = 0
    $baseRow = $null
    $finalRow = $null
    $postRow = $null
    $periodicCount = 0
    $periodicCfgs = New-Object 'System.Collections.Generic.List[string]'
    $sampleRowsSeen = 0
    $prevSampleRel = [long]0
    $maxGap = [long]0
    $minuteCount = 0
    $prevMinuteRound = -1
    $recBefore = 0
    $recHidden = 0
    $recRestored = 0
    $recCfg = @{}

    foreach ($line in [System.IO.File]::ReadLines($jsonlPath)) {
        if ([string]::IsNullOrWhiteSpace($line)) { continue }
        $lineCount++
        try { $row = $line | ConvertFrom-Json } catch { throw "Invalid JSON on JSONL line $lineCount" }
        if ($row.arch -ne $Arch) { throw "Row $lineCount arch '$($row.arch)' != '$Arch'" }
        if ([int]$row.gdi -le 0 -or [int]$row.user -le 0 -or [uint64]$row.heap_alloc -eq 0 -or [int]$row.goroutines -le 0) {
            throw "Row $lineCount has zero/invalid gdi/user/heap/goroutines counters"
        }
        if ([uint64]$row.private_bytes -eq 0) {
            throw "Row $lineCount private_bytes is 0 (Private Bytes read failure cannot be recorded as success)"
        }
        $rel = [long]$row.rel_ms
        if ($rel -lt 0 -or [long]$row.dib_est -lt 0) { throw "Row $lineCount negative rel_ms/dib_est" }
        if ($havePrev -and $rel -lt $prevRel) { throw "Non-monotonic rel_ms at JSONL row ${lineCount}: $rel < $prevRel" }
        $prevRel = $rel
        $havePrev = $true
        $stg = [string]$row.stage
        $stages[$stg] = $true

        switch ([string]$row.kind) {
            'sample' {
                if ($sampleRowsSeen -gt 0) {
                    $gap = $rel - $prevSampleRel
                    if ($gap -gt $maxGap) { $maxGap = $gap }
                }
                $prevSampleRel = $rel
                $sampleRowsSeen++
                switch ($stg) {
                    'baseline' { $baseCount++; $baseRow = $row }
                    'final' { $finalCount++; $finalRow = $row }
                    'post_run' { $postCount++; $postRow = $row }
                    'periodic' { $periodicCount++; $periodicCfgs.Add([string]$row.config) }
                }
            }
            'minute' {
                $mRound = [int]$row.round
                if ($minuteCount -gt 0 -and $mRound -le $prevMinuteRound) {
                    throw "Minute progress record $minuteCount has no round progress ($mRound <= $prevMinuteRound)"
                }
                $prevMinuteRound = $mRound
                $minuteCount++
            }
            'reclaim' {
                if ($recCfg.ContainsKey($stg)) {
                    if ($recCfg[$stg] -ne [string]$row.config) { throw "Reclaim stage $stg config changed mid-run" }
                } else { $recCfg[$stg] = [string]$row.config }
                if ($stg -eq 'reclaim_before') { $recBefore++ }
                elseif ($stg -eq 'reclaim_hidden') { $recHidden++ }
                elseif ($stg -eq 'reclaim_restored') { $recRestored++ }
            }
            default { throw "Row $lineCount unknown kind '$($row.kind)'" }
        }
    }

    if ($lineCount -ne [int]$sum.samples -or $lineCount -lt 6) {
        throw "JSONL sample count ($lineCount) != summary samples ($($sum.samples)) or < 6"
    }
    foreach ($reqStage in @('baseline', 'periodic', 'final', 'reclaim_before', 'reclaim_hidden', 'reclaim_restored', 'post_run')) {
        if (!$stages.ContainsKey($reqStage)) { throw "Missing required stage in samples: $reqStage" }
    }
    if ($baseCount -ne 1 -or $finalCount -ne 1 -or $postCount -ne 1 -or $null -eq $baseRow -or $null -eq $finalRow -or $null -eq $postRow) {
        throw "Expected unique baseline/final/post_run sample rows (got $baseCount/$finalCount/$postCount)"
    }
    if ([long]$finalRow.rel_ms - [long]$baseRow.rel_ms -lt [Math]::Floor([double]$sum.effective_ns / 1000000.0) -or
        [int]$finalRow.round -ne [int]$sum.completed_rounds -or [int]$postRow.round -ne [int]$sum.completed_rounds) {
        throw 'Sample timeline or final rounds disagree with summary'
    }
    if ($null -eq $baseRow.config -or [string]$baseRow.config -eq '' -or [string]$baseRow.config -ne [string]$finalRow.config) {
        throw "Baseline and final state config labels differ or empty"
    }
    if ([int]$baseRow.edit_children -ne [int]$finalRow.edit_children -or [int]$baseRow.edit_children -le 0) {
        throw "Baseline and final native EDIT child counts differ or zero"
    }
    foreach ($pc in $periodicCfgs) {
        if ($pc -ne [string]$baseRow.config) { throw "Periodic sample config differs from baseline steady config" }
    }

    # Summary counters must match corresponding sample rows.
    if ([int]$sum.baseline.gdi -ne [int]$baseRow.gdi -or [int]$sum.baseline.user -ne [int]$baseRow.user -or
        [int]$sum.final.gdi -ne [int]$finalRow.gdi -or [int]$sum.final.user -ne [int]$finalRow.user -or
        [int]$sum.post_run.gdi -ne [int]$postRow.gdi -or [int]$sum.post_run.goroutines -ne [int]$postRow.goroutines) {
        throw "Summary baseline/final/post_run handle counters disagree with JSONL sample rows"
    }

    # Handle net growth after warmup must be <= 0 on identical state.
    if ([int]$finalRow.gdi -gt [int]$baseRow.gdi -or [int]$finalRow.user -gt [int]$baseRow.user) {
        throw "Post-warmup handle growth: GDI $($baseRow.gdi)->$($finalRow.gdi) USER $($baseRow.user)->$($finalRow.user)"
    }
    if ([long]$sum.net.gdi -ne ([long]$finalRow.gdi - [long]$baseRow.gdi) -or [long]$sum.net.user -ne ([long]$finalRow.user - [long]$baseRow.user)) {
        throw "Summary net handle deltas do not match final-baseline"
    }

    if ($periodicCount -lt 1 -or ([double]$sum.requested_minutes -ge 30 -and $periodicCount -lt 60)) {
        throw "Insufficient steady periodic samples: $periodicCount"
    }
    if ($maxGap -gt 30000 -or $maxGap -ne [long]$sum.max_sample_gap_ms) {
        throw "Max sample gap $maxGap ms (summary $($sum.max_sample_gap_ms)) exceeds 30000 ms or mismatches summary"
    }

    $targetFromMin = [double]$sum.requested_minutes * 60.0 * 1000000000.0
    if ([long]$sum.target_ns -le 0 -or [long]$sum.effective_ns -lt ([long]$sum.target_ns - 1000) -or [long]$sum.effective_ns -lt ([long]$targetFromMin - 1000)) {
        throw "Effective duration too short: effective_ns=$($sum.effective_ns) target_ns=$($sum.target_ns) requested_minutes=$($sum.requested_minutes)"
    }
    if ([Math]::Abs([double]$sum.effective_seconds - ([double]$sum.effective_ns / 1000000000.0)) -gt 0.001) {
        throw "effective_seconds inconsistent with effective_ns"
    }

    if ([int]$sum.min_rounds -lt 1 -or [int]$sum.completed_rounds -lt [int]$sum.min_rounds) {
        throw "Completed rounds below minimum ($($sum.completed_rounds) < $($sum.min_rounds))"
    }
    if ([double]$sum.requested_minutes -ge 30 -and ([int]$sum.min_rounds -lt 30 -or [int]$sum.completed_rounds -lt 30)) {
        throw "Long run requires >= 30 full rounds per arch"
    }

    $needMinutes = [int][Math]::Floor([double]$sum.requested_minutes)
    if ($minuteCount -ne [int]$sum.minute_records -or $minuteCount -lt $needMinutes) {
        throw "Minute progress records count=$minuteCount summary=$($sum.minute_records) required>=$needMinutes"
    }

    if ($recRestored -ne [int]$sum.reclaims -or $recBefore -lt $recRestored -or $recBefore -gt ($recRestored + 1) -or $recHidden -lt $recRestored -or $recHidden -gt $recBefore) {
        throw "Reclaim stage counts inconsistent: before=$recBefore hidden=$recHidden restored=$recRestored summary=$($sum.reclaims)"
    }

    foreach ($cov in @('modals', 'reclaims', 'close_cancels', 'batch_rejects', 'search_cancels', 'text_completions', 'table_checks', 'diff_jumps')) {
        if ($sum.PSObject.Properties.Name -notcontains $cov -or [int]$sum.$cov -lt 1) {
            throw "Scenario coverage missing or zero: $cov"
        }
    }
    if ([double]$sum.requested_minutes -ge 30 -and ([int]$sum.modals -lt 30 -or [int]$sum.reclaims -lt 10 -or [int]$sum.text_completions -lt 10)) {
        throw "Long run scenario coverage below minimum thresholds"
    }
    if ($sum.memory_status -ne 'stable' -and $sum.memory_status -ne 'needs_review') {
        throw "Invalid memory_status: $($sum.memory_status)"
    }
    if ([string]::IsNullOrWhiteSpace([string]$sum.memory_note)) {
        throw "memory_note must describe early/mid/late segment comparison"
    }
    if ([int]$sum.post_run.goroutines -gt [int]$sum.baseline.goroutines + 4) {
        throw "Post-run goroutines did not converge: base=$($sum.baseline.goroutines) post=$($sum.post_run.goroutines)"
    }

    return [pscustomobject]@{
        Arch = $Arch
        Samples = $lineCount
        MaxGapMS = $maxGap
        CompletedRounds = [int]$sum.completed_rounds
        EffectiveSeconds = [double]$sum.effective_seconds
        BaseGDI = [int]$baseRow.gdi
        FinalGDI = [int]$finalRow.gdi
        PeakGDI = [int]$sum.peak.gdi
        BaseUser = [int]$baseRow.user
        FinalUser = [int]$finalRow.user
        PeakUser = [int]$sum.peak.user
        MemoryStatus = [string]$sum.memory_status
    }
}

function Invoke-P34ValidateOnly {
    param([string]$Dir)
    $resolved = (Resolve-Path -LiteralPath $Dir -ErrorAction Stop).ProviderPath
    if (!(Test-Path -LiteralPath $resolved -PathType Container)) {
        throw "ValidateDir is not a directory: $resolved"
    }
    $sumFiles = @(Get-ChildItem -LiteralPath $resolved -Filter 'summary-*.json' -File | Where-Object { $_.Name -match '^summary-(amd64|386)\.json$' })
    if ($sumFiles.Count -eq 0) {
        throw "No per-arch summary-<arch>.json files found in $resolved"
    }
    $manifestPath = Join-Path $resolved 'summary.json'
    if (Test-Path -LiteralPath $manifestPath -PathType Leaf) {
        $batch = Get-Content -LiteralPath $manifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
        $expected = switch ($batch.arch_selection) {
            'all' { 'amd64'; '386' }
            'amd64' { 'amd64' }
            '386' { '386' }
            default { throw 'Unknown batch architecture' }
        }
        if ($batch.complete -ne $true -or @($expected).Count -ne $sumFiles.Count -or
            @($batch.arches).Count -ne $sumFiles.Count) { throw 'Incomplete architecture batch' }
        foreach ($cpu in $expected) {
            if ($sumFiles.Name -notcontains "summary-$cpu.json" -or $batch.arches.arch -notcontains $cpu) {
                throw "Missing batch results for $cpu"
            }
        }
    }
    foreach ($f in $sumFiles) {
        $null = $f.Name -match '^summary-(amd64|386)\.json$'
        $arch = $Matches[1]
        $r = Test-P34Artifacts -Dir $resolved -Arch $arch
        Write-Output ("P34 validate-only OK arch={0} samples={1} rounds={2} effective_s={3:N3} max_gap_ms={4}" -f $r.Arch, $r.Samples, $r.CompletedRounds, $r.EffectiveSeconds, $r.MaxGapMS)
    }
}

$global:LASTEXITCODE = 0
try {
    if ($ValidateOnly) {
        if ([string]::IsNullOrWhiteSpace($ValidateDir)) { throw '-ValidateOnly requires -ValidateDir <dir>.' }
        Invoke-P34ValidateOnly -Dir $ValidateDir
        $global:LASTEXITCODE = 0
        return
    }

    if ([double]::IsNaN($Minutes) -or [double]::IsInfinity($Minutes) -or $Minutes -le 0) {
        throw 'Minutes must be a positive number.'
    }
    if ([string]::IsNullOrWhiteSpace($OutDir)) {
        throw 'Live runs require -OutDir <new directory outside module>.'
    }

    $root = (Resolve-Path -LiteralPath (Split-Path -Parent $PSScriptRoot)).ProviderPath
    $repoRoot = Split-Path -Parent $root
    if ((Split-Path -Leaf $repoRoot) -eq 'framework' -and (Test-Path -LiteralPath (Join-Path (Split-Path -Parent $repoRoot) 'go.mod'))) {
        $repoRoot = Split-Path -Parent $repoRoot
    }
    if (!(Test-Path -LiteralPath (Join-Path $root 'go.mod') -PathType Leaf)) {
        throw "WinUI module go.mod not found under $root"
    }

    # Refuse overwrite and refuse any path inside the repository/working tree.
    $resolvedOut = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutDir)
    $rootPrefix = $root.TrimEnd('\') + '\'
    $repoPrefix = $repoRoot.TrimEnd('\') + '\'
    if ($resolvedOut.TrimEnd('\') -eq $root.TrimEnd('\') -or $resolvedOut.StartsWith($rootPrefix, [System.StringComparison]::OrdinalIgnoreCase) -or
        $resolvedOut.TrimEnd('\') -eq $repoRoot.TrimEnd('\') -or $resolvedOut.StartsWith($repoPrefix, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw "OutDir must be outside the module/repository: $resolvedOut"
    }
    if (Test-Path -LiteralPath $resolvedOut) {
        throw "OutDir already exists; refusing to overwrite existing results: $resolvedOut"
    }

    $goCmd = Get-Command -Name $GoExe -CommandType Application -ErrorAction Stop | Select-Object -First 1
    $goPath = $goCmd.Source

    $envNames = @('CGO_ENABLED', 'GOOS', 'GOARCH', 'GOTOOLCHAIN', 'GOWORK', 'WINUI_P34_MIXED_MINUTES')
    $oldEnv = @{}
    foreach ($name in $envNames) { $oldEnv[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }

    New-Item -ItemType Directory -Path $resolvedOut | Out-Null
    Push-Location -LiteralPath $root
    try {
        $env:CGO_ENABLED = '0'
        $env:GOOS = 'windows'
        $env:GOTOOLCHAIN = 'local'
        $env:GOWORK = 'off'
        $env:WINUI_P34_MIXED_MINUTES = $Minutes.ToString([System.Globalization.CultureInfo]::InvariantCulture)

        $arches = @('amd64', '386')
        if ($Arch -ne 'all') { $arches = @($Arch) }

        $goTimeoutSec = [int][Math]::Ceiling($Minutes * 60.0) + 180
        $outerTimeoutSec = $goTimeoutSec + 240
        $archSummaries = New-Object 'System.Collections.Generic.List[object]'
        $batchStart = Get-Date

        # PowerShell variable names are case-insensitive. Keep the original selection.
        $requestedArch = $Arch
        foreach ($arch in $arches) {
            $env:GOARCH = $arch
            $rawPath = Join-Path $resolvedOut "raw-$arch.log"
            $errPath = Join-Path $resolvedOut "stderr-$arch.log"
            $jsonlPath = Join-Path $resolvedOut "samples-$arch.jsonl"
            $csvPath = Join-Path $resolvedOut "samples-$arch.csv"
            $sumPath = Join-Path $resolvedOut "summary-$arch.json"

            $argLine = 'test -mod=readonly -count=1 -v -timeout=' + $goTimeoutSec + 's -run=^TestP34MixedResources$ ./uitest'
            $startedAt = Get-Date
            Write-Output ("P34 stress-mixed start arch={0} minutes={1} go_timeout_s={2} outer_timeout_s={3} out={4}" -f $arch, $Minutes, $goTimeoutSec, $outerTimeoutSec, $resolvedOut)
            $sw = [System.Diagnostics.Stopwatch]::StartNew()
            $p = Start-Process -WindowStyle Hidden -FilePath $goPath -ArgumentList $argLine -WorkingDirectory $root -PassThru `
                -RedirectStandardOutput $rawPath -RedirectStandardError $errPath
            # Cache native process handle immediately: on Windows PowerShell 5.1 accessing
            # HasExited without a cached handle can make ExitCode return $null.
            $procHandle = $p.Handle
            $timedOut = $false
            $deadline = [DateTime]::UtcNow.AddSeconds($outerTimeoutSec)
            try {
                while ($true) {
                    $p.Refresh()
                    if ($p.HasExited) { break }
                    if ([DateTime]::UtcNow -gt $deadline) {
                        $timedOut = $true
                        & taskkill.exe /PID $p.Id /T /F 2>$null | Out-Null
                        break
                    }
                    Start-Sleep -Milliseconds 500
                }
                if (!$p.HasExited) {
                    $null = $p.WaitForExit(30000)
                } else {
                    $p.WaitForExit()
                }
                $rawExit = $null
                try { $rawExit = $p.ExitCode } catch { $rawExit = $null }
                if ($null -eq $rawExit) {
                    throw "Process ExitCode could not be read for arch=$arch (refusing to treat unknown exit code as 0)"
                }
                $exitCode = [int]$rawExit
                if ($timedOut -and $exitCode -eq 0) { $exitCode = -1 }
            } finally {
                $sw.Stop()
                $p.Dispose()
            }
            $finishedAt = Get-Date
            $wallSec = [Math]::Round($sw.Elapsed.TotalSeconds, 3)
            Write-Output ("P34 stress-mixed process exit arch={0} exit={1} timed_out={2} wall_s={3}" -f $arch, $exitCode, $timedOut, $wallSec)

            # Stream P34SAMPLE lines from raw log into JSONL and CSV incrementally.
            $csvCols = @('kind', 'arch', 'rel_ms', 'stage', 'round', 'minute', 'gdi', 'user', 'heap_alloc', 'private_bytes', 'working_set', 'goroutines', 'dib_est', 'edit_children', 'cell_text_ops', 'text_reads', 'diff_jumps', 'reclaims', 'config')
            $utf8 = New-Object System.Text.UTF8Encoding($false)
            $jlWriter = $null
            $csvWriter = $null
            try {
                $jlWriter = New-Object System.IO.StreamWriter($jsonlPath, $false, $utf8)
                $csvWriter = New-Object System.IO.StreamWriter($csvPath, $false, $utf8)
                $csvWriter.WriteLine(($csvCols -join ','))
                $summaryLines = 0
                $goSummary = $null
                foreach ($line in [System.IO.File]::ReadLines($rawPath)) {
                    if ($line.StartsWith('P34SAMPLE ')) {
                        $payload = $line.Substring(10)
                        $jlWriter.WriteLine($payload)
                        $row = $payload | ConvertFrom-Json
                        $vals = @()
                        foreach ($c in $csvCols) {
                            $v = $row.$c
                            if ($null -eq $v) { $v = '' }
                            $sv = [string]$v
                            if ($sv.Contains(',') -or $sv.Contains('"') -or $sv.Contains("`n")) {
                                $sv = '"' + $sv.Replace('"', '""') + '"'
                            }
                            $vals += $sv
                        }
                        $csvWriter.WriteLine(($vals -join ','))
                    } elseif ($line.StartsWith('P34SUMMARY ')) {
                        $summaryLines++
                        $goSummary = $line.Substring(11) | ConvertFrom-Json
                    }
                }
            } finally {
                if ($null -ne $jlWriter) { $jlWriter.Dispose() }
                if ($null -ne $csvWriter) { $csvWriter.Dispose() }
            }
            if ($summaryLines -ne 1 -or $null -eq $goSummary) {
                throw "Expected 1 P34SUMMARY line in $rawPath, found $summaryLines (process exit=$exitCode timed_out=$timedOut)"
            }

            if ([double]$goSummary.requested_minutes -ne $Minutes) {
                throw "Test duration request does not match -Minutes $Minutes for $arch"
            }
            # Write per-arch summary JSON (Go summary fields + script process metadata).
            $sumMap = [ordered]@{}
            foreach ($prop in $goSummary.PSObject.Properties) { $sumMap[$prop.Name] = $prop.Value }
            $sumMap['process_exit_code'] = [int]$exitCode
            $sumMap['timed_out'] = [bool]$timedOut
            $sumMap['wall_seconds'] = $wallSec
            $sumMap['started_at'] = $startedAt.ToString('o')
            $sumMap['finished_at'] = $finishedAt.ToString('o')
            $sumMap['go_test_timeout_seconds'] = $goTimeoutSec
            $sumMap['outer_timeout_seconds'] = $outerTimeoutSec
            $sumMap['raw_log'] = (Split-Path $rawPath -Leaf)
            $sumMap['stderr_log'] = (Split-Path $errPath -Leaf)
            $sumMap['samples_jsonl'] = (Split-Path $jsonlPath -Leaf)
            $sumMap['samples_csv'] = (Split-Path $csvPath -Leaf)
            Write-P34Utf8File -Path $sumPath -Content ($sumMap | ConvertTo-Json -Depth 10)

            # Full artifact validation (checks process exit code, timeout, PASS markers, duration,
            # stages, sample counts, <=30s gaps, handle deltas, Private Bytes > 0, goroutines, etc.).
            $r = Test-P34Artifacts -Dir $resolvedOut -Arch $arch
            $archSummaries.Add($sumMap)
            Write-Output ("P34 stress-mixed verified arch={0} effective_s={1:N3} rounds={2} reclaims={3} samples={4} gdi={5}->{6} (peak {7}) user={8}->{9} (peak {10}) max_gap_ms={11} mem={12}" -f `
                $r.Arch, $r.EffectiveSeconds, $r.CompletedRounds, [int]$sumMap['reclaims'], $r.Samples, $r.BaseGDI, $r.FinalGDI, $r.PeakGDI, $r.BaseUser, $r.FinalUser, $r.PeakUser, $r.MaxGapMS, $r.MemoryStatus)
        }

        $batchEnd = Get-Date
        $manifest = [ordered]@{
            complete = $true
            requested_minutes = $Minutes
            arch_selection = $requestedArch
            started_at = $batchStart.ToString('o')
            finished_at = $batchEnd.ToString('o')
            go_exe = $goPath
            arches = $archSummaries.ToArray()
        }
        Write-P34Utf8File -Path (Join-Path $resolvedOut 'summary.json') -Content ($manifest | ConvertTo-Json -Depth 10)
        Write-Output ("P34 stress-mixed all complete arch={0} minutes={1} out={2}" -f $requestedArch, $Minutes, $resolvedOut)
        $global:LASTEXITCODE = 0
    } finally {
        foreach ($name in $oldEnv.Keys) {
            [Environment]::SetEnvironmentVariable($name, $oldEnv[$name])
        }
        Pop-Location
    }
} catch {
    $global:LASTEXITCODE = 1
    throw
}
