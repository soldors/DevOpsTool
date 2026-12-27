[CmdletBinding()]
param(
    [ValidateRange(1, 3600)][int]$Seconds = 5,
    [ValidateRange(0, 60000)][int]$WarmupMs = 2000,
    [string]$OutDir = '',
    [string]$GoExe = 'go',
    [int]$TimeoutSec = 600
)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
if ([string]::IsNullOrWhiteSpace($OutDir)) { $OutDir = Join-Path $repo '.cache\longrun-stress' }
$outFull = [System.IO.Path]::GetFullPath($OutDir)
New-Item -ItemType Directory -Force -Path $outFull | Out-Null
$report = Join-Path $outFull 'longrun-report.json'
$cpu = Join-Path $outFull 'longrun-cpu.pprof'
$mem = Join-Path $outFull 'longrun-heap.pprof'
$log = Join-Path $outFull 'longrun.log'

$env:OPSTOOL_LONGRUN_STRESS = '1'
$env:OPSTOOL_LONGRUN_SECONDS = "$Seconds"
$env:OPSTOOL_LONGRUN_WARMUP_MS = "$WarmupMs"
$env:OPSTOOL_LONGRUN_REPORT = $report
$env:OPSTOOL_LONGRUN_CPUPROFILE = $cpu
$env:OPSTOOL_LONGRUN_MEMPROFILE = $mem
$env:CGO_ENABLED = '0'

Push-Location $repo
try {
    & $GoExe test -count=1 -v -run '^TestLongRunResourceStress$' ./cmd/opstool -timeout "$($TimeoutSec)s" 2>&1 |
        Tee-Object -FilePath $log
    $code = $LASTEXITCODE
} finally {
    Pop-Location
}

if (-not (Test-Path $report)) {
    Write-Output "LONGRUN_FAIL no report: $report (go test exit $code)"
    exit 1
}
$r = Get-Content -Raw -LiteralPath $report | ConvertFrom-Json
Write-Output ''
Write-Output "LONGRUN_VERDICT=$($r.verdict)"
Write-Output "report=$report  cpu=$cpu  heap=$mem  log=$log"
$r.phases | Select-Object name, ops, seconds, throughputPerSec, bytesPerOp, heapBefore, heapAfter,
    gdiStart, gdiEnd, gdiPeak, userStart, userEnd, userPeak, workingSetBefore, workingSetAfter, goroutinesEnd |
    Format-Table -AutoSize
Write-Output ("ring: cap={0} len={1} total={2} sqlBytes={3} maxBytes={4} evictedByBytes={5}" -f `
    $r.ringCapacity, $r.ringLen, $r.ringTotal, $r.ringSqlBytes, $r.ringMaxBytes, $r.ringEvicted)
Write-Output 'checks:'
$r.checks.PSObject.Properties | ForEach-Object { Write-Output ("  {0} = {1}" -f $_.Name, $_.Value) }
Write-Output ''
Write-Output 'Next:'
Write-Output "  $GoExe tool pprof -top -nodecount=30 `"$cpu`""
Write-Output "  $GoExe tool pprof -top -alloc_space -nodecount=30 `"$mem`""
if ($code -ne 0) { exit $code }
exit 0
