param(
    [string]$GoExe = 'go',
    [switch]$Win7
)
$ErrorActionPreference = 'Stop'
$GoExe = (Get-Command -Name $GoExe -CommandType Application -ErrorAction Stop).Source
$old = @{}
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    foreach ($name in 'CGO_ENABLED','GOOS','GOARCH','GOTOOLCHAIN') {
        $old[$name] = [Environment]::GetEnvironmentVariable($name)
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOTOOLCHAIN = 'local'
    if ($Win7) {
        $root = & $GoExe env GOROOT
        if ($LASTEXITCODE -ne 0 -or !(Select-String -Quiet -LiteralPath (Join-Path $root 'src\syscall\exec_windows.go') -SimpleMatch 'isLegacyWin7ConsoleHandle')) {
            throw 'Win7 requires the XTLS/go-win7 patched SDK.'
        }
    }
    foreach ($arch in 'amd64','386') {
        $env:GOARCH = $arch
        Write-Output "WinUI $GoExe windows/$arch"
        $deps = & $GoExe list -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' ./internal/winui/...
        if ($LASTEXITCODE -ne 0 -or !$deps) { throw "Cannot enumerate WinUI dependencies ($arch)" }
        $foreign = $deps | Where-Object { $_ -notmatch '^(opstool/internal/winui/|golang.org/x/sys/)' }
        if ($foreign) { throw "Unexpected WinUI dependencies ($arch) $foreign" }
        & $GoExe test -v -count=1 ./internal/winui/...
        if ($LASTEXITCODE -ne 0) { throw "WinUI tests failed ($arch)" }
    }
}
finally {
    foreach ($name in $old.Keys) {
        [Environment]::SetEnvironmentVariable($name, $old[$name])
    }
    Pop-Location
}
