[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$ProjectDir,
    [Parameter(Mandatory)][string]$Module,
    [string]$WinUI = (Split-Path -Parent $PSScriptRoot),
    [string]$GoExe = 'go'
)
$ErrorActionPreference = 'Stop'
$go = (Get-Command -Name $GoExe -CommandType Application).Source
$src = (Get-Item -LiteralPath $WinUI).FullName
$dest = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($ProjectDir).TrimEnd('\')
if ($Module -cnotmatch '\A[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)*\z' -or
    $Module -match '\.(/|$)' -or $Module -eq 'github.com/soldors/winui') { throw 'Invalid application module name.' }
if (!(Select-String -Quiet -LiteralPath (Join-Path $src 'go.mod') -Pattern '^module github\.com/soldors/winui$')) {
    throw 'Expected a local WinUI module.'
}
if (!$dest -or ($dest+'\').StartsWith(($src.TrimEnd('\')+'\'),[StringComparison]::OrdinalIgnoreCase)) {
    throw 'Choose a project directory outside WinUI.'
}
if (Test-Path -LiteralPath $dest) {
    if (!(Test-Path -LiteralPath $dest -PathType Container) -or [IO.Directory]::GetFileSystemEntries($dest).Length) {
        throw 'Project destination must be empty.'
    }
}
$parent = Split-Path -Parent $dest
[IO.Directory]::CreateDirectory($parent) | Out-Null
$stage = Join-Path $parent ('.winui-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $stage | Out-Null
$old = @{}
try {
    foreach ($name in 'GOWORK','GOTOOLCHAIN','GOPROXY','CGO_ENABLED') {
        $old[$name] = [Environment]::GetEnvironmentVariable($name)
    }
    $env:GOWORK = 'off'
    $env:GOTOOLCHAIN = 'local'
    $env:GOPROXY = 'off'
    $env:CGO_ENABLED = '0'
    Push-Location -LiteralPath $stage
    try {
        [IO.File]::Copy((Join-Path $src 'templates/main_windows.go.tmpl'), (Join-Path $stage 'main_windows.go'))
        [IO.File]::Copy((Join-Path $src 'go.sum'), (Join-Path $stage 'go.sum'))
        & $go mod init $Module
        if ($LASTEXITCODE) { throw 'Invalid application module.' }
        & $go mod edit '-go=1.26.0' '-require=github.com/soldors/winui@v0.0.0' "-replace=github.com/soldors/winui=$($src.Replace('\','/'))"
        if ($LASTEXITCODE) { throw 'Cannot link local WinUI.' }
        & $go mod tidy
        if ($LASTEXITCODE) { throw 'Offline setup failed. Check SDK and populate the module cache from WinUI/go.sum.' }
    } finally { Pop-Location }
    if (Test-Path -LiteralPath $dest) {
        if ([IO.Directory]::GetFileSystemEntries($dest).Length) { throw 'Destination changed.' }
        foreach ($name in 'go.mod','go.sum','main_windows.go') {
            [IO.File]::Move((Join-Path $stage $name), (Join-Path $dest $name))
        }
    } else {
        [IO.Directory]::Move($stage, $dest)
    }
    "PROJECT=$dest"
} finally {
    foreach ($name in $old.Keys) { [Environment]::SetEnvironmentVariable($name,$old[$name]) }
    if (Test-Path -LiteralPath $stage) {
        foreach ($name in 'go.mod','go.sum','main_windows.go') {
            [IO.File]::Delete((Join-Path $stage $name))
        }
        [IO.Directory]::Delete($stage)
    }
}
