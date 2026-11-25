param(
    [string]$OutputPath = "reports/core/v33/C33-03/checks/C3499-resource-metrics-rerun.txt"
)

$ErrorActionPreference = "Stop"
$env:CGO_ENABLED = "0"
$lines = & go test -count=1 -v -run '^TestV33C3486WidePerformance$' ./internal/core/result 2>&1
$exitCode = $LASTEXITCODE
$lines | Set-Content -Path $OutputPath -Encoding utf8
exit $exitCode
