<#
.SYNOPSIS
Entry-level regression for the HY4 Windows gate. Every scenario calls the
NORMAL verify-windows.ps1 entry (the same file users run), against temporary
git fixtures made from scripts/verify/fixtures/gate-repo. No product code,
committed UI assertion, real desktop or user data is touched.

Covers the联审 false-pass cases:
  - pass events with non-zero package/process exit
  - go test -list compile failure vs explicit no-match
  - -IncludeBuild actually invoking build acceptance
  - -SkipDesktop starting no UI test and listing the unverified scope
  - short SHA unique resolution, full SHA exact HEAD gating
#>
[CmdletBinding()]
param([string]$OutputDir = (Join-Path $PSScriptRoot '../../../.cache/hy4-gate-regression'))

$ErrorActionPreference = 'Stop'
$lib = Join-Path $PSScriptRoot 'lib.ps1'
. $lib

$template = Join-Path $PSScriptRoot 'fixtures/gate-repo'
$verify   = Join-Path (Split-Path -Parent $PSScriptRoot) 'verify-windows.ps1'
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

$script:results = @()

function Check {
    param([string]$Name, [bool]$Ok, [string]$Detail)
    $script:results += [pscustomobject]@{ Scene=$Name; Pass=$Ok; Detail=$Detail }
    $tag = if ($Ok) { 'PASS' } else { 'FAIL' }
    Write-Host ("[{0}] {1}: {2}" -f $tag, $Name, $Detail)
}

function Invoke-Git {
    param([string]$Repo, [string[]]$GitArgs)
    $saved = Get-Location
    $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    try {
        Set-Location -LiteralPath $Repo
        $out = & git @GitArgs 2>&1
        $ec = $LASTEXITCODE
        if ($ec -ne 0) { throw ("git {0} failed ({1}): {2}" -f ($GitArgs -join ' '), $ec, ($out | Out-String).Trim()) }
        return ($out | Out-String).Trim()
    } finally {
        $ErrorActionPreference = $old
        Set-Location $saved
    }
}

function New-GateFixture {
    param([string]$Name)
    $root = Join-Path $OutputDir ("fixture-" + $Name)
    if (Test-Path -LiteralPath $root) { Remove-Item -LiteralPath $root -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $root | Out-Null
    Copy-Item -Path (Join-Path $template '*') -Destination $root -Recurse -Force

    Invoke-Git -Repo $root -GitArgs @('init','-q')
    Invoke-Git -Repo $root -GitArgs @('config','user.email','hy4-regression@example.invalid')
    Invoke-Git -Repo $root -GitArgs @('config','user.name','HY4 Regression')
    Invoke-Git -Repo $root -GitArgs @('add','-A')
    Invoke-Git -Repo $root -GitArgs @('commit','-q','-m','base gate fixture')
    $baseSha = (Invoke-Git -Repo $root -GitArgs @('rev-parse','HEAD')).Trim()

    Copy-Item -LiteralPath (Join-Path $root 'cmd/opstool/invalid.go.fixture') `
              -Destination (Join-Path $root 'cmd/opstool/invalid.go') -Force
    Invoke-Git -Repo $root -GitArgs @('add','-A')
    Invoke-Git -Repo $root -GitArgs @('commit','-q','-m','deliberately unbuildable fixture')
    $badSha = (Invoke-Git -Repo $root -GitArgs @('rev-parse','HEAD')).Trim()
    Invoke-Git -Repo $root -GitArgs @('checkout','-q','--detach',$baseSha)

    return [pscustomobject]@{ Root=$root; BaseSha=$baseSha; BadSha=$badSha }
}

function Invoke-Gate {
    param(
        [Parameter(Mandatory=$true)][string]$Root,
        [Parameter(Mandatory=$true)][string]$Sha,
        [Parameter(Mandatory=$true)][string]$Out,
        [hashtable]$Extra = @{},
        [switch]$RelativeTree
    )
    $scenarioOut = Join-Path $OutputDir $Out
    New-Item -ItemType Directory -Force -Path $scenarioOut | Out-Null
    $reportPath = Join-Path $scenarioOut 'report.json'
    if (Test-Path -LiteralPath $reportPath) { Remove-Item -LiteralPath $reportPath -Force }

    $saved = Get-Location
    $ec = -1
    try {
        if ($RelativeTree) { Set-Location -LiteralPath $Root; $treeArg = '.' }
        else { $treeArg = $Root }
        & $verify -Tree $treeArg -CandidateSha $Sha -OutputDir $scenarioOut -Mode quick @Extra
        $ec = $LASTEXITCODE
    } finally {
        Set-Location $saved
    }

    $report = $null
    if (Test-Path -LiteralPath $reportPath) {
        try { $report = Get-Content -LiteralPath $reportPath -Raw -ErrorAction Stop | ConvertFrom-Json } catch { $report = $null }
    }
    return [pscustomobject]@{ Exit=$ec; Report=$report; Out=$scenarioOut }
}

function Has-Reason {
    param($Report, [string]$Prefix)
    if ($null -eq $Report) { return $false }
    if (-not $Report.PSObject.Properties['GateDecision']) { return $false }
    $rs = @($Report.GateDecision.Reasons)
    foreach ($r in $rs) { if ([string]$r -like ($Prefix + '*')) { return $true } }
    return $false
}

function Has-Unverified {
    param($Report, [string]$Prefix)
    if ($null -eq $Report) { return $false }
    if (-not $Report.PSObject.Properties['Unverified']) { return $false }
    foreach ($u in @($Report.Unverified)) { if ([string]$u -like ($Prefix + '*')) { return $true } }
    return $false
}

# 1. Per-test pass must NOT hide a non-zero package/process exit.
try {
    $f = New-GateFixture 'nonzero'
    $savedForce = $env:HY4_GATE_FORCE_EXIT
    $env:HY4_GATE_FORCE_EXIT = '7'
    try {
        $r = Invoke-Gate -Root $f.Root -Sha $f.BaseSha -Out 'nonzero' -Extra @{ Tests=@('TestGateFixture') }
    } finally {
        if ($null -eq $savedForce) { Remove-Item 'Env:HY4_GATE_FORCE_EXIT' -ErrorAction SilentlyContinue }
        else { $env:HY4_GATE_FORCE_EXIT = $savedForce }
    }
    $p = $r.Report.CandidateStatus.TestGateFixture
    $run = $r.Report.CandidateRuns[0]
    $ok = ($r.Exit -eq $script:HY4_EXIT.FAIL) -and ($p -eq 'pass') -and `
          ((Has-Reason $r.Report 'package-fail') -or (Has-Reason $r.Report 'chunk-nonzero') -or (Has-Reason $r.Report 'exit-unconfirmed'))
    Check 'nonzero-exit-fails-gate' $ok ("exit=$($r.Exit) case=$p pkgFail=$($run.PackageFail) code=$($run.ExitCode) confirmed=$($run.ExitConfirmed) reasons=$(@($r.Report.GateDecision.Reasons) -join ',')")
} catch { Check 'nonzero-exit-fails-gate' $false $_.Exception.Message }

# 2. A failing `go test -list` is a gate failure, not an empty selection.
try {
    $f = New-GateFixture 'discovery'
    Invoke-Git -Repo $f.Root -GitArgs @('checkout','-q','--detach',$f.BadSha) | Out-Null
    $r = Invoke-Gate -Root $f.Root -Sha $f.BadSha -Out 'discovery' -Extra @{ SkipDesktop=$true }
    $ok = ($r.Exit -eq $script:HY4_EXIT.FAIL) -and (-not $r.Report.Discovery.Ok) -and `
          (@($r.Report.CandidateRuns).Count -eq 0) -and (Has-Unverified $r.Report 'test-discovery')
    Check 'discovery-build-error' $ok ("exit=$($r.Exit) discoveryOk=$($r.Report.Discovery.Ok) reason=$($r.Report.Discovery.Reason) runs=$(@($r.Report.CandidateRuns).Count)")
} catch { Check 'discovery-build-error' $false $_.Exception.Message }

# 3. Explicit no-match is documented as unverified, distinct from discovery failure.
try {
    $f = New-GateFixture 'nomatch'
    $r = Invoke-Gate -Root $f.Root -Sha $f.BaseSha -Out 'explicit-no-match' -Extra @{ Tests=@('TestDoesNotExistAnywhere'); SkipDesktop=$true }
    $ok = ($r.Exit -eq $script:HY4_EXIT.FAIL) -and $r.Report.Discovery.Ok -and `
          (Has-Unverified $r.Report 'explicit-selection-no-match') -and (Has-Reason $r.Report 'explicit-selection-no-match')
    Check 'explicit-no-match' $ok ("exit=$($r.Exit) discoveryOk=$($r.Report.Discovery.Ok) selected=$(@($r.Report.Selection.Tests).Count) reasons=$(@($r.Report.GateDecision.Reasons) -join ',')")
} catch { Check 'explicit-no-match' $false $_.Exception.Message }

# 4. -IncludeBuild really runs build acceptance and records exit code in the report.
try {
    $f = New-GateFixture 'include-build'
    $marker = Join-Path $f.Root 'scripts/called.marker'
    if (Test-Path -LiteralPath $marker) { Remove-Item -LiteralPath $marker -Force }
    $r = Invoke-Gate -Root $f.Root -Sha $f.BaseSha -Out 'include-build' -Extra @{ IncludeBuild=$true; SkipDesktop=$true }
    $b = $r.Report.Build
    $ok = ($r.Exit -eq $script:HY4_EXIT.FAIL) -and ($null -ne $b) -and ($b.BuildExit -eq 17) -and `
          (Test-Path -LiteralPath $marker) -and (Has-Reason $r.Report 'build-acceptance-failed')
    Check 'include-build-wired' $ok ("exit=$($r.Exit) buildNull=$($null -eq $b) buildExit=$($b.BuildExit) marker=$(Test-Path -LiteralPath $marker)")
} catch { Check 'include-build-wired' $false $_.Exception.Message }

# 5. -SkipDesktop starts no UI test; short SHA resolves uniquely via Git.
try {
    $f = New-GateFixture 'skip-short'
    $marker = Join-Path $OutputDir 'skip-short\ui-marker.txt'
    if (Test-Path -LiteralPath $marker) { Remove-Item -LiteralPath $marker -Force }
    $savedMarker = $env:HY4_GATE_TEST_MARKER
    $env:HY4_GATE_TEST_MARKER = $marker
    $short = $f.BaseSha.Substring(0,7)
    try {
        $r = Invoke-Gate -Root $f.Root -Sha $short -Out 'skip-short' `
            -Extra @{ Tests=@('TestGateFixture'); SkipDesktop=$true } -RelativeTree
    } finally {
        if ($null -eq $savedMarker) { Remove-Item 'Env:HY4_GATE_TEST_MARKER' -ErrorAction SilentlyContinue }
        else { $env:HY4_GATE_TEST_MARKER = $savedMarker }
    }
    $ok = ($r.Exit -eq $script:HY4_EXIT.PASS) -and $r.Report.SkipDesktop -and `
          (@($r.Report.CandidateRuns).Count -eq 0) -and (@($r.Report.BaselineRuns).Count -eq 0) -and `
          (Has-Unverified $r.Report 'native-ui-tests') -and `
          ($r.Report.Candidate.Resolved -eq $f.BaseSha) -and (-not (Test-Path -LiteralPath $marker))
    $resolvedShort = ''
    if ($null -ne $r.Report -and $r.Report.Candidate.Resolved -and $r.Report.Candidate.Resolved.Length -ge 7) {
        $resolvedShort = $r.Report.Candidate.Resolved.Substring(0,7)
    }
    Check 'skip-desktop-short-sha' $ok ("exit=$($r.Exit) skip=$($r.Report.SkipDesktop) runs=$(@($r.Report.CandidateRuns).Count) resolved=$resolvedShort marker=$(Test-Path -LiteralPath $marker)")
} catch { Check 'skip-desktop-short-sha' $false $_.Exception.Message }

# 6. A full SHA that exists but is not HEAD must be rejected.
try {
    $f = New-GateFixture 'head-mismatch'
    $r = Invoke-Gate -Root $f.Root -Sha $f.BadSha -Out 'head-mismatch' -Extra @{ SkipDesktop=$true }
    Check 'full-sha-head-gating' ($r.Exit -eq $script:HY4_EXIT.BAD_INPUT) ("exit=$($r.Exit) head=$($f.BaseSha.Substring(0,7)) supplied=$($f.BadSha.Substring(0,7))")
} catch { Check 'full-sha-head-gating' $false $_.Exception.Message }

# 7. Baseline-only discovered test must be executed and reported, not skipped
#    just because the candidate side does not list it.
try {
    $invTemplate = Join-Path $PSScriptRoot 'fixtures/inventory-repo'
    function New-InventoryFixture {
        param([string]$Name)
        $cand = Join-Path $OutputDir ("fixture-inventory-$Name-candidate")
        $base = Join-Path $OutputDir ("fixture-inventory-$Name-baseline")
        foreach ($dir in @($cand, $base)) {
            if (Test-Path -LiteralPath $dir) { Remove-Item -LiteralPath $dir -Recurse -Force }
            New-Item -ItemType Directory -Force -Path $dir | Out-Null
            Copy-Item -Path (Join-Path $invTemplate '*') -Destination $dir -Recurse -Force
            Invoke-Git -Repo $dir -GitArgs @('init','-q')
            Invoke-Git -Repo $dir -GitArgs @('config','user.email','hy4-regression@example.invalid')
            Invoke-Git -Repo $dir -GitArgs @('config','user.name','HY4 Regression')
        }
        Copy-Item -LiteralPath (Join-Path $base 'cmd/opstool/baseline_only_test.go.fixture') `
                  -Destination (Join-Path $base 'cmd/opstool/baseline_only_test.go') -Force
        Remove-Item -LiteralPath (Join-Path $base 'cmd/opstool/baseline_only_test.go.fixture') -Force
        Invoke-Git -Repo $cand -GitArgs @('add','-A')
        Invoke-Git -Repo $cand -GitArgs @('commit','-q','-m','inventory candidate')
        Invoke-Git -Repo $base -GitArgs @('add','-A')
        Invoke-Git -Repo $base -GitArgs @('commit','-q','-m','inventory baseline with baseline-only test')
        $candSha = (Invoke-Git -Repo $cand -GitArgs @('rev-parse','HEAD')).Trim()
        $baseSha = (Invoke-Git -Repo $base -GitArgs @('rev-parse','HEAD')).Trim()
        return [pscustomobject]@{ Candidate=$cand; CandidateSha=$candSha; Baseline=$base; BaselineSha=$baseSha }
    }
    $f = New-InventoryFixture 'baseline-only'
    $r = Invoke-Gate -Root $f.Candidate -Sha $f.CandidateSha -Out 'inventory-baseline-only' `
        -Extra @{ BaselineTree=$f.Baseline; BaselineSha=$f.BaselineSha }
    $baseOnlyTest = 'TestNativeOnlyInBaseline'
    $notSelectedTest = 'TestInventoryNotSelected'
    $ok = ($r.Exit -eq $script:HY4_EXIT.FAIL) -and `
          ($r.Report.BaselineStatus.$baseOnlyTest -eq 'fail') -and `
          ($r.Report.CandidateStatus.$baseOnlyTest -eq 'absent') -and `
          (@($r.Report.Reconcile.BaselineOnly) -contains $baseOnlyTest) -and `
          (Has-Reason $r.Report ('baseline-only-failure:' + $baseOnlyTest)) -and `
          (@($r.Report.Inventory.BaselineOnlyExists) -contains $baseOnlyTest) -and `
          (@($r.Report.Inventory.CandidateNotSelected) -contains $notSelectedTest) -and `
          (@($r.Report.Inventory.BaselineNotSelected) -contains $notSelectedTest)
    $notSelectedDetail = ''
    if (@($r.Report.Inventory.CandidateNotSelected) -contains $notSelectedTest) { $notSelectedDetail = 'candidate=not_selected' }
    if (@($r.Report.Inventory.BaselineNotSelected) -contains $notSelectedTest) { $notSelectedDetail += ' baseline=not_selected' }
    Check 'baseline-only-inventory-executed' $ok ("exit=$($r.Exit) baseStatus=$($r.Report.BaselineStatus.$baseOnlyTest) candStatus=$($r.Report.CandidateStatus.$baseOnlyTest) baseOnly=$(@($r.Report.Reconcile.BaselineOnly) -join ',') notSelected=$($notSelectedDetail.Trim()) reasons=$(@($r.Report.GateDecision.Reasons) -join ',')")
} catch { Check 'baseline-only-inventory-executed' $false $_.Exception.Message }

function New-RepoFixture {
    param([string]$Name, [scriptblock]$Mutate = $null)
    $root = Join-Path $OutputDir ("fixture-" + $Name)
    if (Test-Path -LiteralPath $root) { Remove-Item -LiteralPath $root -Recurse -Force }
    New-Item -ItemType Directory -Force -Path $root | Out-Null
    Copy-Item -Path (Join-Path $template '*') -Destination $root -Recurse -Force
    if ($null -ne $Mutate) { & $Mutate $root }
    Invoke-Git -Repo $root -GitArgs @('init','-q')
    Invoke-Git -Repo $root -GitArgs @('config','user.email','hy4-regression@example.invalid')
    Invoke-Git -Repo $root -GitArgs @('config','user.name','HY4 Regression')
    Invoke-Git -Repo $root -GitArgs @('add','-A')
    Invoke-Git -Repo $root -GitArgs @('commit','-q','-m',("$Name fixture"))
    $sha = (Invoke-Git -Repo $root -GitArgs @('rev-parse','HEAD')).Trim()
    return [pscustomobject]@{ Root=$root; Sha=$sha }
}

# 8. Desktop-enabled quick with zero selected tests must fail, not pass empty.
try {
    $f = New-RepoFixture 'zero-selection' {
        param($root)
        Remove-Item -LiteralPath (Join-Path $root 'cmd/opstool/gate_test.go') -Force
    }
    $r = Invoke-Gate -Root $f.Root -Sha $f.Sha -Out 'zero-selection'
    $ok = ($r.Exit -eq $script:HY4_EXIT.FAIL) -and `
          (@($r.Report.Selection.Tests).Count -eq 0) -and `
          (@($r.Report.CandidateRuns).Count -eq 0) -and `
          (@($r.Report.BaselineRuns).Count -eq 0) -and `
          (Has-Reason $r.Report 'quick-selection-empty') -and `
          (Has-Unverified $r.Report 'quick-selection-empty')
    Check 'quick-zero-selection-fails' $ok ("exit=$($r.Exit) selected=$(@($r.Report.Selection.Tests).Count) runs=$(@($r.Report.CandidateRuns).Count) reasons=$(@($r.Report.GateDecision.Reasons) -join ',')")
} catch { Check 'quick-zero-selection-fails' $false $_.Exception.Message }

# 9. An explicitly requested name absent on BOTH sides must fail even when the
#    other requested tests pass.
try {
    $f = New-RepoFixture 'explicit-mixed'
    $r = Invoke-Gate -Root $f.Root -Sha $f.Sha -Out 'explicit-mixed' `
        -Extra @{ Tests=@('TestGateFixture','TestDoesNotExistAnywhere') }
    $ok = ($r.Exit -eq $script:HY4_EXIT.FAIL) -and `
          ($r.Report.CandidateStatus.TestGateFixture -eq 'pass') -and `
          (Has-Reason $r.Report 'explicit-selection-not-present') -and `
          (Has-Unverified $r.Report 'explicit-selection-not-present:both:')
    Check 'explicit-missing-both-fails' $ok ("exit=$($r.Exit) fixture=$($r.Report.CandidateStatus.TestGateFixture) reasons=$(@($r.Report.GateDecision.Reasons) -join ',')")
} catch { Check 'explicit-missing-both-fails' $false $_.Exception.Message }

# 10. Root exits early while a descendant holds the redirected pipe. The wall
#     budget must cover drain + descendant cleanup; CleanupDone=true only after
#     the job reports zero active processes.
try {
    $f = New-RepoFixture 'orphan' {
        param($root)
        Copy-Item -LiteralPath (Join-Path $root 'cmd/opstool/orphan_test.go.fixture') `
                  -Destination (Join-Path $root 'cmd/opstool/orphan_test.go') -Force
    }
    $fakeGo = Join-Path $PSScriptRoot 'fixtures/fake-go.ps1'
    $pidFile = Join-Path $OutputDir 'orphan-child.pid'
    if (Test-Path -LiteralPath $pidFile) { Remove-Item -LiteralPath $pidFile -Force }
    $savedPidFile = $env:HY4_ORPHAN_PID_FILE
    $env:HY4_ORPHAN_PID_FILE = $pidFile
    try {
        $r = Invoke-Gate -Root $f.Root -Sha $f.Sha -Out 'orphan-root' `
            -Extra @{ Tests=@('TestFakeOrphanOne'); Runner=$fakeGo; GoTestTimeoutSec=1; WallTimeoutSec=3 }
    } finally {
        if ($null -eq $savedPidFile) { Remove-Item 'Env:HY4_ORPHAN_PID_FILE' -ErrorAction SilentlyContinue }
        else { $env:HY4_ORPHAN_PID_FILE = $savedPidFile }
    }
    $run = @($r.Report.CandidateRuns)[0]
    $childPid = ''
    if (Test-Path -LiteralPath $pidFile) { $childPid = ([System.IO.File]::ReadAllText($pidFile)).Trim() }
    $childAlive = $false
    if ($childPid) { try { $childAlive = [bool](Get-Process -Id ([int]$childPid) -ErrorAction SilentlyContinue) } catch {} }
    $ok = ($r.Exit -eq $script:HY4_EXIT.FAIL) -and ($null -ne $run) -and `
          ($r.Report.CandidateStatus.TestFakeOrphanOne -eq 'pass') -and `
          ($run.TimedOut -eq $true) -and ($run.DrainTimedOut -eq $true) -and `
          ($run.CleanupDone -eq $true) -and ($run.CleanupScope -eq 'job') -and `
          ($run.ActiveProcessesAfter -eq 0) -and (-not $childAlive) -and `
          (Has-Reason $r.Report 'chunk-timeout')
    Check 'orphan-root-drain-cleanup' $ok ("exit=$($r.Exit) status=$($r.Report.CandidateStatus.TestFakeOrphanOne) timeout=$($run.TimedOut) drain=$($run.DrainTimedOut) clean=$($run.CleanupDone)/$($run.CleanupScope) active=$($run.ActiveProcessesAfter) childAlive=$childAlive")
} catch { Check 'orphan-root-drain-cleanup' $false $_.Exception.Message }

# 11. Root exits immediately; a detached child does NOT hold the output pipe.
#     Drain completes, but CleanupDone must only become true after the job is
#     empty and the child is actually gone.
try {
    $f = New-RepoFixture 'loose-child' {
        param($root)
        Copy-Item -LiteralPath (Join-Path $root 'cmd/opstool/loose_child_test.go.fixture') `
                  -Destination (Join-Path $root 'cmd/opstool/loose_child_test.go') -Force
    }
    $fakeGo = Join-Path $PSScriptRoot 'fixtures/fake-go.ps1'
    $pidFile = Join-Path $OutputDir 'loose-child.pid'
    if (Test-Path -LiteralPath $pidFile) { Remove-Item -LiteralPath $pidFile -Force }
    $savedPidFile = $env:HY4_ORPHAN_PID_FILE
    $env:HY4_ORPHAN_PID_FILE = $pidFile
    try {
        $r = Invoke-Gate -Root $f.Root -Sha $f.Sha -Out 'loose-child' `
            -Extra @{ Tests=@('TestFakeLooseChildOne'); Runner=$fakeGo; GoTestTimeoutSec=1; WallTimeoutSec=10 }
    } finally {
        if ($null -eq $savedPidFile) { Remove-Item 'Env:HY4_ORPHAN_PID_FILE' -ErrorAction SilentlyContinue }
        else { $env:HY4_ORPHAN_PID_FILE = $savedPidFile }
    }
    $run = @($r.Report.CandidateRuns)[0]
    $childPid = ''
    if (Test-Path -LiteralPath $pidFile) { $childPid = ([System.IO.File]::ReadAllText($pidFile)).Trim() }
    $childAlive = $false
    if ($childPid) { try { $childAlive = [bool](Get-Process -Id ([int]$childPid) -ErrorAction SilentlyContinue) } catch {} }
    $ok = ($r.Exit -eq $script:HY4_EXIT.PASS) -and ($null -ne $run) -and `
          ($r.Report.CandidateStatus.TestFakeLooseChildOne -eq 'pass') -and `
          ($run.TimedOut -eq $false) -and ($run.DrainTimedOut -eq $false) -and `
          ($run.CleanupDone -eq $true) -and ($run.CleanupScope -eq 'job') -and `
          ($run.ActiveProcessesAfter -eq 0) -and (-not $childAlive)
    Check 'loose-child-cleanup-confirmed' $ok ("exit=$($r.Exit) status=$($r.Report.CandidateStatus.TestFakeLooseChildOne) timeout=$($run.TimedOut) drain=$($run.DrainTimedOut) clean=$($run.CleanupDone)/$($run.CleanupScope) active=$($run.ActiveProcessesAfter) childAlive=$childAlive")
} catch { Check 'loose-child-cleanup-confirmed' $false $_.Exception.Message }

# 12. Job binding failure must abort the run and fail the gate with diagnostics.
try {
    $f = New-RepoFixture 'binding-failure'
    $savedMismatch = $env:HY4_TEST_JOB_NAME_MISMATCH
    $env:HY4_TEST_JOB_NAME_MISMATCH = '1'
    try {
        $r = Invoke-Gate -Root $f.Root -Sha $f.Sha -Out 'binding-failure' `
            -Extra @{ Tests=@('TestGateFixture'); GoTestTimeoutSec=1; WallTimeoutSec=10 }
    } finally {
        if ($null -eq $savedMismatch) { Remove-Item 'Env:HY4_TEST_JOB_NAME_MISMATCH' -ErrorAction SilentlyContinue }
        else { $env:HY4_TEST_JOB_NAME_MISMATCH = $savedMismatch }
    }
    $run = @($r.Report.CandidateRuns)[0]
    $ok = ($r.Exit -eq $script:HY4_EXIT.FAIL) -and ($null -ne $run) -and `
          ($run.JobAssigned -eq $false) -and ($run.CleanupDone -eq $false) -and `
          ($run.CleanupScope -eq 'binding-failed') -and `
          (-not [string]::IsNullOrEmpty([string]$run.BindingError)) -and `
          ($r.Report.CandidateStatus.TestGateFixture -ne 'pass') -and `
          (Has-Reason $r.Report 'chunk-cleanup-failed')
    Check 'job-binding-failure-fails-gate' $ok ("exit=$($r.Exit) status=$($r.Report.CandidateStatus.TestGateFixture) assigned=$($run.JobAssigned) clean=$($run.CleanupDone)/$($run.CleanupScope) err=$($run.BindingError) reasons=$(@($r.Report.GateDecision.Reasons) -join ',')")
} catch { Check 'job-binding-failure-fails-gate' $false $_.Exception.Message }

$summary = [pscustomobject]@{
    Tool        = 'hy4-gate-regression'
    Version     = $script:HY4_VERSION
    GeneratedAt = (Get-Date).ToString('o')
    Entry       = $verify
    Fixture     = $template
    Total       = $script:results.Count
    Passed      = @($script:results | Where-Object { $_.Pass }).Count
    Failed      = @($script:results | Where-Object { -not $_.Pass }).Count
    Results     = $script:results
}
$summaryPath = Join-Path $OutputDir 'gate-regression-report.json'
[System.IO.File]::WriteAllText($summaryPath, ($summary | ConvertTo-Json -Depth 10))
Write-Host ("GATE-REGRESSION total={0} passed={1} failed={2}" -f $summary.Total,$summary.Passed,$summary.Failed)
Write-Host ("GATE-REGRESSION REPORT " + $summaryPath)
if ($summary.Failed -gt 0) { exit 1 }
exit 0
