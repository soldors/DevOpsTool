param(
    [string]$GoExe = 'go',
    [switch]$Win7
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$script = Join-Path $root 'framework\winui\scripts\test-winui.ps1'
& $script -GoExe $GoExe -Win7:$Win7

# Only the consuming repository has this constraint. Match whole import
# paths: the Win32 bindings still use xcgui/xcc (constants).
$old = @{}
Push-Location -LiteralPath $root
try {
    foreach ($name in 'CGO_ENABLED','GOOS','GOARCH','GOTOOLCHAIN','GOWORK') {
        $old[$name] = [Environment]::GetEnvironmentVariable($name)
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOTOOLCHAIN = 'local'
    $env:GOWORK = 'off'
    foreach ($arch in 'amd64','386') {
        $env:GOARCH = $arch
        $deps = & $GoExe list -mod=readonly -deps -test ./...
        if ($LASTEXITCODE -ne 0 -or !$deps) { throw "Cannot enumerate OpsTool dependencies ($arch)" }
        $legacy = $deps -cmatch '^github\.com/twgh/xcgui/(wapi/wutil|xc|svgp)$'
        if ($legacy) { throw "Unexpected OpsTool dependencies ($arch) $legacy" }
    }
}
finally {
    foreach ($name in $old.Keys) { [Environment]::SetEnvironmentVariable($name, $old[$name]) }
    Pop-Location
}

# The standalone consumer has its own go.mod and is outside both ./... patterns.
& (Join-Path $root 'examples\loganalyzer\scripts\test-loganalyzer.ps1') -GoExe $GoExe
