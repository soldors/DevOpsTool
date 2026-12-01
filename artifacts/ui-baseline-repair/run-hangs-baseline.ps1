param(
    [string]$Root = 'D:/Codes/DevOpsTool/.cache/deepseek-ui-baseline-repair/worktree',
    [string]$Exe = 'artifacts/ui-baseline-repair/opstool-baseline.test.exe',
    [string]$Out = 'artifacts/ui-baseline-repair/hangs-baseline-individual.log',
    [int]$PerTestSeconds = 45
)
$ErrorActionPreference = 'Continue'
$exe = Join-Path $Root $Exe
$out = Join-Path $Root $Out
$hangs = (Get-Content (Join-Path $Root 'artifacts/core-sql-import-reliability/ui/known-hangs.json') -Raw | ConvertFrom-Json).hangs
"" | Set-Content $out
$summary = @()
foreach ($t in $hangs) {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $stdout = Join-Path $env:TEMP "bhang-$t.out"
    $stderr = Join-Path $env:TEMP "bhang-$t.err"
    $p = Start-Process -FilePath $exe -ArgumentList @("-test.run", "^$t$", "-test.v", "-test.count=1", "-test.timeout", "$($PerTestSeconds)s") -PassThru -NoNewWindow -RedirectStandardOutput $stdout -RedirectStandardError $stderr
    $finished = $true
    try { Wait-Process -Id $p.Id -Timeout ($PerTestSeconds + 15) -ErrorAction Stop } catch { $finished = $false }
    if (-not $finished) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
    $p.Refresh()
    $code = if ($finished) { $p.ExitCode } else { 'KILLED' }
    $elapsed = [math]::Round($sw.Elapsed.TotalSeconds, 1)
    $text = ''
    try { $text = (Get-Content $stdout -Raw) + (Get-Content $stderr -Raw) } catch {}
    $verdict = 'UNKNOWN'
    if ($text -match '(?m)^--- PASS:') { $verdict = 'PASS' }
    elseif ($text -match '(?m)^--- FAIL:') { $verdict = 'FAIL' }
    elseif ($text -match '(?m)^--- SKIP:') { $verdict = 'SKIP' }
    elseif ($text -match 'test timed out') { $verdict = 'TIMEOUT' }
    elseif ($code -eq 'KILLED') { $verdict = 'TIMEOUT' }
    $detail = ''
    $m = [regex]::Match($text, '(?m)^\s+\S+\.go:\d+: .*$')
    if ($m.Success) { $detail = $m.Value.Trim() }
    $summary += [pscustomobject]@{ test = $t; verdict = $verdict; exit = $code; seconds = $elapsed; detail = $detail }
    "[{0}] {1} exit={2} {3}s {4}" -f $verdict, $t, $code, $elapsed, $detail | Add-Content $out
}
$summary | ConvertTo-Json | Set-Content ($out -replace '\.log$', '.json')
$summary | Group-Object verdict | Select-Object Name, Count | Format-Table -AutoSize
