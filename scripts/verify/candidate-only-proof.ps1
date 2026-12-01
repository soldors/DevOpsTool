<#
M4 proof: EXCLUSIVELY create a TEMPORARY failing test in the candidate tree,
run the SAME lib primitives against candidate + baseline, and assert the
reconciler detects a candidate-only failure. If a file with the target name
already exists its bytes are preserved and the proof REFUSES to run (never
overwrite). The temporary file is deleted in finally so the candidate worktree
is left clean; no product code or committed UI assertion is touched.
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
$lib = Join-Path $PSScriptRoot 'lib.ps1'
. $lib

$CandidateTree = (Resolve-Path -LiteralPath $CandidateTree).Path
$BaselineTree = (Resolve-Path -LiteralPath $BaselineTree).Path
if ([string]::IsNullOrEmpty($BaselineSha)) { $BaselineSha = $CandidateSha }
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

$cr = Resolve-CommitSha -Tree $CandidateTree -Sha $CandidateSha
$br = Resolve-CommitSha -Tree $BaselineTree -Sha $BaselineSha
$cCheck = Test-TreeMatches -Tree $CandidateTree -ExpectedSha $CandidateSha -ResolvedFull $cr.Full
$bCheck = Test-TreeMatches -Tree $BaselineTree -ExpectedSha $BaselineSha -ResolvedFull $br.Full
if (-not $cr.Ok -or -not $br.Ok -or -not $cCheck.Ok -or -not $bCheck.Ok) {
    Write-Hy4 "BAD_INPUT candidate=$($cCheck.Head)/$CandidateSha baseline=$($bCheck.Head)/$BaselineSha"; exit $script:HY4_EXIT.BAD_INPUT
}

$testName = 'TestHY4CandidateOnlySentinel'
$tmpFile = Join-Path $CandidateTree 'cmd/opstool/hy4_candidate_only_sentinel_windows_test.go'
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
    SentinelRemoved = $false; CandidateTreeClean = $false; ProofJsonWritten = $false
    ExitCode = $script:HY4_EXIT.FAIL
}

# ---- EXCLUSIVE create: refuse and preserve any pre-existing file ----------
if ([System.IO.File]::Exists($tmpFile)) {
    $orig = [System.IO.File]::ReadAllBytes($tmpFile)
    $proof.Error = 'collision: sentinel path already exists; original bytes preserved, proof refused'
    $proof.SentinelRemoved = $false
    $proof.CandidateTreeClean = $true   # we did not touch it
    $proof.ExitCode = $script:HY4_EXIT.BAD_INPUT
    $wrote = $false
    $proof.ProofJsonWritten = $true
    try {
        [System.IO.File]::WriteAllText((Join-Path $OutputDir 'proof.json'), ($proof | ConvertTo-Json -Depth 8)); $wrote = $true
    } catch {
        $proof.ProofJsonWritten = $false
        Write-Hy4 "proof.json write failed: $($_.Exception.Message)"
    }
    # Byte-for-byte preservation assertion.
    $now = [System.IO.File]::ReadAllBytes($tmpFile)
    $same = ($orig.Length -eq $now.Length)
    if ($same) { for ($i=0; $i -lt $orig.Length; $i++) { if ($orig[$i] -ne $now[$i]) { $same = $false; break } } }
    Write-Hy4 "COLLISION refused; original bytes preserved=$same; proofJson=$wrote"
    if (-not $wrote) { exit $script:HY4_EXIT.FAIL }
    exit $script:HY4_EXIT.BAD_INPUT
}

$handle = $null
try {
    # CreateNew guarantees exclusivity: fails if another actor created the file.
    $handle = [System.IO.File]::Open($tmpFile, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
    $bytes = [System.Text.Encoding]::UTF8.GetBytes($src)
    $handle.Write($bytes, 0, $bytes.Length)
    $handle.Close(); $handle = $null
    Write-Hy4 "sentinel exclusively created: $tmpFile"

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
    if ($proof.Detected) { $proof.ExitCode = $script:HY4_EXIT.PASS }
} catch {
    $proof.Error = $_.Exception.Message
} finally {
    if ($null -ne $handle) { try { $handle.Close() } catch {} }
    if ([System.IO.File]::Exists($tmpFile)) {
        [System.IO.File]::Delete($tmpFile)
        Write-Output ("[hy4] sentinel removed: " + $tmpFile)
    }
    $proof.SentinelRemoved = -not [System.IO.File]::Exists($tmpFile)
    $proof.CandidateTreeClean = $proof.SentinelRemoved
}

# proof.json write failure MUST fail the proof.
$wrote = $false
$proof.ProofJsonWritten = $true
try {
    [System.IO.File]::WriteAllText((Join-Path $OutputDir 'proof.json'), ($proof | ConvertTo-Json -Depth 8))
    $wrote = $true
    Write-Hy4 'proof.json written'
} catch {
    $proof.ProofJsonWritten = $false
    Write-Hy4 "proof.json write failed: $($_.Exception.Message)"
}
if (-not $wrote) { Write-Hy4 'proof.json write failure -> FAIL'; exit $script:HY4_EXIT.FAIL }
Write-Output ("[hy4] candidate-only proof detected=" + $proof.Detected + " clean=" + $proof.CandidateTreeClean + " err=" + $proof.Error)
exit $proof.ExitCode
