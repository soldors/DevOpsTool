<#
.SYNOPSIS
M3 build acceptance standalone CLI: reuse scripts/build.ps1, verify PE
architecture, file length, SHA256 and -smoke -render gdi exit codes for BOTH
architectures. The actual work lives in lib.ps1::Invoke-BuildAcceptance so the
main gate can call the same logic without spawning a nested process.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)][string]$Tree,
    [Parameter(Mandatory=$true)][string]$CandidateSha,
    [Parameter(Mandatory=$true)][string]$OutputDir,
    [string]$GoExe = 'go',
    [int]$SmokeTimeoutSec = 30,
    [switch]$Win7,
    [string]$GoExeWin7 = ''
)
$ErrorActionPreference = 'Stop'
$lib = Join-Path $PSScriptRoot 'lib.ps1'
. $lib

$resolved = Resolve-CommitSha -Tree $Tree -Sha $CandidateSha
if (-not $resolved.Ok) { Write-Hy4 "BAD_INPUT CandidateSha not uniquely resolvable: $CandidateSha"; exit $script:HY4_EXIT.BAD_INPUT }

$r = Invoke-BuildAcceptance -Tree $Tree -ExpectedSha $resolved.Full -OutputDir $OutputDir `
    -GoExe $GoExe -SmokeTimeoutSec $SmokeTimeoutSec -Win7:$Win7 -GoExeWin7 $GoExeWin7
if (-not [string]::IsNullOrEmpty($r.StageError)) { Write-Hy4 "STAGE ERROR: $($r.StageError)" }
if ($r.Pass) {
    Write-Hy4 "build-acceptance PASS (bad=$($r.Bad)) manifest=$($r.ManifestPath)"
    exit $script:HY4_EXIT.PASS
}
Write-Hy4 "build-acceptance FAIL (bad=$($r.Bad)) manifest=$($r.ManifestPath)"
exit $script:HY4_EXIT.FAIL
