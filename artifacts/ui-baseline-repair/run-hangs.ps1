param(
    [string]$Root = 'D:/Codes/DevOpsTool/.cache/deepseek-ui-baseline-repair/worktree',
    [int]$PerTestSeconds = 45
)
$ErrorActionPreference = 'Continue'
$exe = Join-Path $Root 'artifacts/ui-baseline-repair/opstool-final.test.exe'
$out = Join-Path $Root 'artifacts/ui-baseline-repair/hangs-individual.log'
$hangs = (Get-Content (Join-Path $Root 'artifacts/core-sql-import-reliability/ui/known-hangs.json') -Raw | ConvertFrom-Json).hangs
"" | Set-Content $out
$summary = @()
foreach ($t in $hangs) {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    $p = Start-Process -FilePath $exe -ArgumentList @("-test.run", "^$t$", "-test.v", "-test.count=1", "-test.timeout", "$($PerTestSeconds)s") -PassThru -NoNewWindow -RedirectStandardOutput (Join-Path $env:TEMP "hang-$t.out") -RedirectStandardError (Join-Path $env:TEMP "hang-$t.err")
    $finished = $true
    try { Wait-Process -Id $p.Id -Timeout ($PerTestSeconds + 15) -ErrorAction Stop } catch { $finished = $false }
    if (-not $finished) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
    $p.Refresh()
    $code = if ($finished) { $p.ExitCode } else { 'KILLED' }
    $elapsed = [math]::Round($sw.Elapsed.TotalSeconds, 1)
    $text = ''
    try { $text = (Get-Content (Join-Path $env:TEMP "hang-$t.out") -Raw) + (Get-Content (Join-Path $env:TEMP "hang-$t.err") -Raw) } catch {}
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
$summary | ConvertTo-Json | Set-Content (Join-Path $Root 'artifacts/ui-baseline-repair/hangs-individual.json')
$summary | Group-Object verdict | Select-Object Name, Count | Format-Table -AutoSize
