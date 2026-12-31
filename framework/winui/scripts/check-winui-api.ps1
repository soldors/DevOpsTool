[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Baseline,
    [string]$Current = (Join-Path $PSScriptRoot '../docs/REFERENCE.md'),
    [string]$GoExe = 'go'
)
$ErrorActionPreference = 'Stop'
$before = (Get-Item -LiteralPath $Baseline).FullName
$after = (Get-Item -LiteralPath $Current).FullName
$old = $env:GOWORK
$oldCGO = $env:CGO_ENABLED
Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
try {
    $env:GOWORK = 'off'
    $env:CGO_ENABLED = '0'
    & $GoExe test -count=1 -v -run '^TestP24CompareAPI$' ./uitest -args "-winui-before=$before" "-winui-after=$after"
    if ($LASTEXITCODE) { throw 'API reference comparison failed. Inspect the changes above.' }
} finally {
    $env:GOWORK = $old
    $env:CGO_ENABLED = $oldCGO
    Pop-Location
}
