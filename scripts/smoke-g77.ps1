# Build the current source and run the guarded smoke entry. Never open an
# unverified executable from a different worktree on the input desktop.
$ErrorActionPreference = 'Stop'
$oldCgo = $env:CGO_ENABLED
Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
try {
    $env:CGO_ENABLED = '0'
    & go run ./cmd/opstool -smoke -render gdi
    if ($LASTEXITCODE -ne 0) { throw "Smoke failed ($LASTEXITCODE)" }
    Write-Output 'SMOKE_OK isolated GDI'
}
finally {
    $env:CGO_ENABLED = $oldCgo
    Pop-Location
}
