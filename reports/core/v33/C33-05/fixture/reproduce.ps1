param(
    [Parameter(Mandatory = $true)]
    [string]$CoreRoot,
    [string]$OutputDir = (Join-Path $PSScriptRoot "reproduction"),
    [switch]$ExpectConnectingFailure
)

$ErrorActionPreference = "Stop"
$core = (Resolve-Path -LiteralPath $CoreRoot).Path
$output = New-Item -ItemType Directory -Path $OutputDir -Force
$oldLive = [Environment]::GetEnvironmentVariable("OPSTOOL_PG_LIVE", "Process")
$oldCgo = [Environment]::GetEnvironmentVariable("CGO_ENABLED", "Process")
$env:OPSTOOL_PG_LIVE = "1"
$env:CGO_ENABLED = "0"

try {
    Push-Location -LiteralPath $core
    try {
        $source = (& git rev-parse HEAD).Trim()
        $source | Set-Content -LiteralPath (Join-Path $output.FullName "source-sha.txt") -Encoding utf8
        $cases = @(
            @{ Name = "startup-failures"; Pattern = '^TestV33C3551StartupConfig$' },
            @{ Name = "lifecycle-terminal-states"; Pattern = '^TestV33C3561LifecycleMatrix$' },
            @{ Name = "permission-redaction"; Pattern = '^TestV33C3556PermissionsReadback$' }
        )
        foreach ($case in $cases) {
            $log = Join-Path $output.FullName ($case.Name + ".jsonl")
            & go test -json -tags=live -count=1 -timeout=120s -run $case.Pattern ./internal/adapters/postgres 2>&1 |
                Tee-Object -FilePath $log
            $exitCode = $LASTEXITCODE
            if ($case.Name -eq "lifecycle-terminal-states" -and $ExpectConnectingFailure) {
                if ($exitCode -eq 0) {
                    throw "expected the pre-fix lifecycle case to fail at source $source"
                }
                Write-Output "EXPECTED_FAILURE lifecycle connecting event at source $source"
                continue
            }
            if ($exitCode -ne 0) {
                throw "$($case.Name) failed with exit code $exitCode"
            }
        }
    }
    finally {
        Pop-Location
    }
}
finally {
    if ($null -eq $oldLive) {
        [Environment]::SetEnvironmentVariable("OPSTOOL_PG_LIVE", $null, "Process")
    }
    else {
        [Environment]::SetEnvironmentVariable("OPSTOOL_PG_LIVE", $oldLive, "Process")
    }
    if ($null -eq $oldCgo) {
        [Environment]::SetEnvironmentVariable("CGO_ENABLED", $null, "Process")
    }
    else {
        [Environment]::SetEnvironmentVariable("CGO_ENABLED", $oldCgo, "Process")
    }
}
