<#
Tool self-regression for hy4-windows-verification.
Verifies the runner + classifier against a deterministic local fake-go fixture:
  1. pass        2. fail        3. timeout/hang     4. partial log
  5. no match    6. error exit code                7. process-tree cleanup
  8. real process exit-code capture (no sidecar)
  9. reconciliation groups (common / candidate-only / baseline-only / not-run)
No product code, UI assertion, or real desktop is touched.
#>
[CmdletBinding()]
param([string]$OutputDir = (Join-Path $PSScriptRoot '../../../.cache/hy4-selftest'))
$ErrorActionPreference = 'Continue'
$lib = Join-Path $PSScriptRoot 'lib.ps1'
. $lib
$fixture = Join-Path $PSScriptRoot 'fixtures/fake-go.ps1'
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
$tree = Split-Path -Parent $PSScriptRoot   # repository root; used only as cwd

$results = @()
$script:results = @()
function Check {
    param([string]$Name, [bool]$Ok, [string]$Detail)
    $script:results += [pscustomobject]@{ Scene=$Name; Pass=$Ok; Detail=$Detail }
    $tag = if ($Ok) {'PASS'} else {'FAIL'}
    Write-Output ("[{0}] {1}: {2}" -f $tag, $Name, $Detail)
}

function RunFixture {
    param([string]$Tag, [string[]]$Names, [int]$Wall=8)
    $log = Join-Path $OutputDir ("$Tag.jsonl")
    Invoke-TestChunk -Names $Names -Tree $tree -LogPath $log `
        -RunnerScript $fixture -GoTestTimeoutSec 3 -WallTimeoutSec $Wall
}

# 1. normal pass
$r = RunFixture 'pass' @('FakePassOne','FakePassTwo')
Check 'normal-pass' ($r.Status['FakePassOne'] -eq 'pass' -and $r.Status['FakePassTwo'] -eq 'pass' -and -not $r.TimedOut) ("exit=$($r.ExitCode) statuses=$(($r.Status.Values) -join ',')")

# 2. failure
$r = RunFixture 'fail' @('FakeFailOne')
Check 'failure' ($r.Status['FakeFailOne'] -eq 'fail' -and $r.ExitCode -eq 1) ("exit=$($r.ExitCode) status=$($r.Status['FakeFailOne'])")

# 3. timeout / hang (fixture spawns a child and sleeps)
$pidFile = Join-Path $env:TEMP 'hy4-fixture-child.pid'
if (Test-Path $pidFile) { Remove-Item $pidFile -Force }
$r = RunFixture 'hang' @('FakeHangOne') 6
Check 'timeout-hang' ($r.TimedOut -and $r.Status['FakeHangOne'] -eq 'hang' -and $r.ExitCode -eq 'KILLED_TIMEOUT') ("exit=$($r.ExitCode) timeout=$($r.TimedOut) status=$($r.Status['FakeHangOne'])")

# 4. partial log (run emitted, then exit 2)
$r = RunFixture 'partial' @('FakePartialOne')
Check 'partial-log' ($r.Status['FakePartialOne'] -eq 'interrupted' -and $r.ExitCode -eq 2) ("exit=$($r.ExitCode) status=$($r.Status['FakePartialOne'])")

# 5. no match
$r = RunFixture 'nomatch' @('FakeNoMatchOne')
Check 'no-match' ($r.Status['FakeNoMatchOne'] -eq 'not_run' -and -not $r.Infra) ("exit=$($r.ExitCode) status=$($r.Status['FakeNoMatchOne']) infra=$($r.Infra)")

# 6. error exit code with pass events (exit 7)
$r = RunFixture 'badexit' @('FakeBadExitOne')
Check 'error-exit-code' ($r.ExitCode -eq 7 -and $r.Status['FakeBadExitOne'] -eq 'pass') ("exit=$($r.ExitCode) status=$($r.Status['FakeBadExitOne']) (status kept from log, exit preserved)")

# 6b. infrastructure failure
$r = RunFixture 'infra' @('FakeInfraOne')
Check 'infra-unavailable' ($r.Infra -and $r.Status['FakeInfraOne'] -eq 'infra') ("exit=$($r.ExitCode) infra=$($r.Infra) status=$($r.Status['FakeInfraOne'])")

# 7. process-tree cleanup: child PID from hang scenario must be gone
$childPid = $null
if (Test-Path $pidFile) { $childPid = ([System.IO.File]::ReadAllText($pidFile)).Trim() }
$alive = $false
if ($childPid) { try { $alive = [bool](Get-Process -Id ([int]$childPid) -ErrorAction SilentlyContinue) } catch {} }
Check 'process-tree-cleanup' (-not $alive) ("childPid=$childPid alive=$alive")

# 8. real process exit-code capture (no fixture sidecar involved)
$realOut = Join-Path $OutputDir 'real-exit.out'
$realErr = Join-Path $OutputDir 'real-exit.err'
$cap = Invoke-CapturedProcess -FilePath (Get-Command cmd.exe -ErrorAction Stop).Source `
    -ArgumentList @('/d','/c','exit 7') -WorkingDirectory $tree `
    -StdOutPath $realOut -StdErrPath $realErr -WallTimeoutSec 15
Check 'real-exit-code' ($cap.ExitCode -eq 7 -and $cap.ExitConfirmed -and $cap.ExitCodeSource -eq 'process' -and $cap.CleanupDone) `
    ("exit=$($cap.ExitCode) source=$($cap.ExitCodeSource) confirmed=$($cap.ExitConfirmed) cleanup=$($cap.CleanupDone)")

# 9. reconciliation grouping
$cand = @{ T1='pass'; T2='fail'; T3='pass'; T4='hang'; T5='pass'; T6='fail' }
$base = @{ T1='pass'; T2='fail'; T3='fail'; T4='hang'; T5='pass'; T6='pass' }
$rec = New-ReconcileReport -Candidate $cand -Baseline $base -AllTests @('T1','T2','T3','T4','T5','T6','T7')
$ok = (@($rec.CommonFailures) -contains 'T2') -and (@($rec.CommonHangs) -contains 'T4') -and `
      (@($rec.CandidateOnly) -contains 'T6') -and (@($rec.BaselineOnly) -contains 'T3') -and `
      (@($rec.NotRun) -contains 'T7')
Check 'reconcile-groups' $ok ("commonFail=$($rec.CommonFailures -join ',') candOnly=$($rec.CandidateOnly -join ',') baseOnly=$($rec.BaselineOnly -join ',') notRun=$($rec.NotRun -join ',')")

$summary = [pscustomobject]@{
    GeneratedAt = (Get-Date).ToString('o')
    Fixture     = $fixture
    Total       = $script:results.Count
    Passed      = @($script:results | Where-Object { $_.Pass }).Count
    Failed      = @($script:results | Where-Object { -not $_.Pass }).Count
    Results     = $script:results
}
[System.IO.File]::WriteAllText((Join-Path $OutputDir 'selftest-report.json'), ($summary | ConvertTo-Json -Depth 8))
Write-Output ("SELFTEST total={0} passed={1} failed={2}" -f $summary.Total,$summary.Passed,$summary.Failed)
if ($summary.Failed -gt 0) { exit 1 }
exit 0
