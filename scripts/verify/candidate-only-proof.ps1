<#
M4 proof: inject a TEMPORARY failing test variant into the candidate worktree,
run the SAME runner/reconciler against candidate + baseline, and assert the
reconciler detects a candidate-only failure. The temporary test file is removed
in a finally block so the candidate worktree is left clean; no product code or
committed UI assertion is touched. Uses the same lib primitives as the main
entry (Invoke-TestChunk + New-ReconcileReport), so it proves the tool's logic.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)][string]$CandidateTree,
    [Parameter(Mandatory=$true)][string]$BaselineTree,
    [Parameter(Mandatory=$true)][string]$CandidateSha,
    [string]$BaselineSha = '',
    [Parameter(Mandatory=$true)][string]$OutputDir
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$lib = Join-Path $PSScriptRoot 'lib.ps1'
. $lib

$CandidateTree = (Resolve-Path -LiteralPath $CandidateTree).Path
$BaselineTree = (Resolve-Path -LiteralPath $BaselineTree).Path
if ([string]::IsNullOrEmpty($BaselineSha)) { $BaselineSha = $CandidateSha }
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

$cCheck = Test-TreeMatches -Tree $CandidateTree -ExpectedSha $CandidateSha
$bCheck = Test-TreeMatches -Tree $BaselineTree -ExpectedSha $BaselineSha
if (-not $cCheck.Ok -or -not $bCheck.Ok) {
    Write-Hy4 "BAD_INPUT candidate=$($cCheck.Head) baseline=$($bCheck.Head)"; exit $script:HY4_EXIT.BAD_INPUT
}

$testName = 'TestHY4CandidateOnlySentinel'
$tmpFile = Join-Path $CandidateTree 'cmd/opstool/hy4_candidate_only_sentinel_windows_test.go'
$existed = Test-Path -LiteralPath $tmpFile
$src = @"
// TEMPORARY verification sentinel - removed by candidate-only-proof.ps1.
//go:build windows

package main

import "testing"

func $testName(t *testing.T) { t.Fatalf("intentional candidate-only failure for HY4 reconciliation proof") }
"@

$proof = [pscustomobject]@{
    GeneratedAt = (Get-Date).ToString('o')
    CandidateHead = $cCheck.Head; BaselineHead = $bCheck.Head
    SentinelTest = $testName; Detected = $false; Error = ''
    CandidateOnly = ''; BaselineOnly = ''; CommonFailures = ''; NotRun = ''
    CandidateStatus = ''; BaselineStatus = ''
    SentinelRemoved = $false; CandidateTreeClean = $false
}
try {
    [System.IO.File]::WriteAllText($tmpFile, $src)
    Write-Hy4 "temporary sentinel written: $tmpFile"
    $statusC = @{}; $statusB = @{}
    foreach ($side in @(@('candidate',$CandidateTree), @('baseline',$BaselineTree))) {
        $label = $side[0]; $tree = $side[1]
        if ($label -eq 'candidate') { $map = $statusC } else { $map = $statusB }
        $sideDir = Join-Path $OutputDir $label
        $dataDir = Join-Path $sideDir 'isolated-data'
        New-Item -ItemType Directory -Force -Path $dataDir | Out-Null
        $log = Join-Path $sideDir 'chunk-01.jsonl'
        $r = Invoke-TestChunk -Names @($testName) -Tree $tree -LogPath $log `
                -GoExe 'go' -Package './cmd/opstool' -DataDir $dataDir `
                -GoTestTimeoutSec 30 -WallTimeoutSec 45
        foreach ($k in $r.Status.Keys) { $map[$k] = $r.Status[$k] }
        $kv = @($r.Status.GetEnumerator() | ForEach-Object { "$($_.Key)=$($_.Value)" }) -join ','
        Write-Hy4 "$label chunk: $kv exit=$($r.ExitCode)"
    }
    $rec = New-ReconcileReport -Candidate $statusC -Baseline $statusB -AllTests @($testName)
    $proof.Detected = (@($rec.CandidateOnly) -contains $testName)
    $proof.CandidateOnly = @($rec.CandidateOnly) -join ','
    $proof.BaselineOnly = @($rec.BaselineOnly) -join ','
    $proof.CommonFailures = @($rec.CommonFailures) -join ','
    $proof.NotRun = @($rec.NotRun) -join ','
    $proof.CandidateStatus = @($statusC.GetEnumerator() | ForEach-Object { "$($_.Key)=$($_.Value)" }) -join ','
    $proof.BaselineStatus = @($statusB.GetEnumerator() | ForEach-Object { "$($_.Key)=$($_.Value)" }) -join ','
} catch {
    $proof.Error = $_.Exception.Message
} finally {
    if (-not $existed -and [System.IO.File]::Exists($tmpFile)) {
        [System.IO.File]::Delete($tmpFile)
        Write-Output ("[hy4] sentinel removed: " + $tmpFile)
    }
    $proof.SentinelRemoved = -not [System.IO.File]::Exists($tmpFile)
    $proof.CandidateTreeClean = $proof.SentinelRemoved
    try {
        [System.IO.File]::WriteAllText((Join-Path $OutputDir 'proof.json'), ($proof | ConvertTo-Json -Depth 8))
        Write-Output ("[hy4] proof.json written detected=" + $proof.Detected)
    } catch {
        Write-Output ("[hy4] proof.json write failed: " + $_.Exception.Message)
    }
}
Write-Output ("[hy4] candidate-only proof detected=" + $proof.Detected + " clean=" + $proof.CandidateTreeClean + " err=" + $proof.Error)
if ($proof.Detected -and $proof.CandidateTreeClean) { exit 0 }
exit 1
