param(
    [Parameter(Mandatory = $true)]
    [string]$CoreRoot,
    [string]$OutputDir = (Join-Path $PSScriptRoot "evidence")
)

$ErrorActionPreference = "Stop"
$core = (Resolve-Path -LiteralPath $CoreRoot).Path
$output = New-Item -ItemType Directory -Path $OutputDir -Force
$log = Join-Path $output.FullName "readonly-joint.jsonl"
$pattern = '^TestV33C(3551StartupConfig|3556PermissionsReadback|3561LifecycleMatrix|3566RecoveryAndOwnership|3571ResultExportPaths|3581ResourceMetrics|3586ConsumerContracts)$'
$oldLive = [Environment]::GetEnvironmentVariable("OPSTOOL_PG_LIVE", "Process")
$oldCgo = [Environment]::GetEnvironmentVariable("CGO_ENABLED", "Process")
$oldPg15 = [Environment]::GetEnvironmentVariable("OPSTOOL_V33_PG15", "Process")
$oldPg16 = [Environment]::GetEnvironmentVariable("OPSTOOL_V33_PG16", "Process")

try {
    $env:OPSTOOL_PG_LIVE = "1"
    $env:CGO_ENABLED = "0"
    Push-Location -LiteralPath $core
    try {
        & go test -json -tags=live -count=1 -timeout=180s -run $pattern ./internal/adapters/postgres 2>&1 |
            Tee-Object -FilePath $log
        if ($LASTEXITCODE -ne 0) {
            throw "readonly joint fixture failed with exit code $LASTEXITCODE"
        }
    }
    finally {
        Pop-Location
    }

    $events = @()
    foreach ($line in Get-Content -LiteralPath $log) {
        if (-not $line.Trim()) {
            continue
        }
        try {
            $events += ($line | ConvertFrom-Json -ErrorAction Stop)
        }
        catch {
            continue
        }
    }
    $failed = @($events | Where-Object Action -eq "fail")
    $passed = @($events | Where-Object { $_.Action -eq "pass" -and $_.Test })
    if ($failed.Count -ne 0) {
        throw "readonly joint fixture contains $($failed.Count) failure events"
    }
    [pscustomobject]@{
        CoreRoot = $core
        Evidence = $log
        NamedPassEvents = $passed.Count
        UniqueTests = @($passed.Test | Sort-Object -Unique).Count
        Failures = $failed.Count
    }
}
finally {
    foreach ($entry in @(
        @{ Name = "OPSTOOL_PG_LIVE"; Value = $oldLive },
        @{ Name = "CGO_ENABLED"; Value = $oldCgo },
        @{ Name = "OPSTOOL_V33_PG15"; Value = $oldPg15 },
        @{ Name = "OPSTOOL_V33_PG16"; Value = $oldPg16 }
    )) {
        if ($null -eq $entry.Value) {
            [Environment]::SetEnvironmentVariable($entry.Name, $null, "Process")
        }
        else {
            [Environment]::SetEnvironmentVariable($entry.Name, $entry.Value, "Process")
        }
    }
}
