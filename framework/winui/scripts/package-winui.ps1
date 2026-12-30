# Build a local candidate from the committed module, never from untracked files.
[CmdletBinding(DefaultParameterSetName='Build')]
param(
    [Parameter(Mandatory,ParameterSetName='Build')][string]$OutDir,
    [Parameter(Mandatory,ParameterSetName='Build')][string]$Win7GoExe,
    [Parameter(Mandatory,ParameterSetName='Verify')][string]$Archive,
    [Parameter(Mandatory,ParameterSetName='Verify')][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$ExpectedSHA256
)
$ErrorActionPreference = 'Stop'
function Assert-WinUIHash([string]$Path, [string]$Expected) {
    if ((Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash -ne $Expected) { throw 'WinUI SHA256 mismatch.' }
}
if ($PSCmdlet.ParameterSetName -eq 'Verify') {
    Assert-WinUIHash $Archive $ExpectedSHA256
    'SHA256 MATCH'
    return
}
$Sdk = (Get-Command -Name $Win7GoExe -CommandType Application).Source
$source = Split-Path -Parent $PSScriptRoot
$dest = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutDir)
if (($dest.TrimEnd('\') + '\').StartsWith(($source.TrimEnd('\') + '\'), [StringComparison]::OrdinalIgnoreCase)) {
    throw 'Choose an output directory outside the module.'
}
$oldProxy = $env:GOPROXY
Push-Location -LiteralPath $source
try {
    $dirty = git status --porcelain -- .
    if ($LASTEXITCODE -or $dirty) { throw 'A clean module in a Git checkout is required.' }
    $rev = git rev-parse --verify HEAD
    if ($LASTEXITCODE -or !$rev) { throw 'No committed source.' }
    $tree = git rev-parse --verify "$($rev):./"
    if ($LASTEXITCODE -or !$tree) { throw 'Cannot resolve module directory.' }
    $repo = git rev-parse --show-toplevel
    if ($LASTEXITCODE -or !$repo) { throw 'Cannot resolve Git root.' }
    [IO.Directory]::CreateDirectory($dest) | Out-Null
    $name = "winui-source-$($rev.Substring(0,12)).zip"
    $final = Join-Path $dest $name
    if ((Test-Path -LiteralPath $final) -or (Test-Path -LiteralPath "$final.sha256")) {
        throw 'Candidate already exists. Choose another output directory.'
    }
    $work = Join-Path $dest ('.check-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $work | Out-Null
    $zip = Join-Path $work $name
    # An archive from a subdirectory applies the working prefix again,
    # even though $tree already points at the module.
    git -C $repo archive --format=zip --prefix=winui/ "--output=$zip" $tree
    if ($LASTEXITCODE) { throw 'Archive failed.' }
    Expand-Archive -LiteralPath $zip -DestinationPath $work
    $module = Join-Path $work 'winui'
    if (!(Select-String -Quiet -LiteralPath (Join-Path $module 'go.mod') -Pattern '^module github\.com/soldors/winui$')) {
        throw 'Unexpected module.'
    }
    # Use the archived gate to test the unpacked candidate offline.
    $env:GOPROXY = 'off'
    $check = Join-Path $module 'scripts\test-winui.ps1'
    & $check
    if ($LASTEXITCODE) { throw 'Standard SDK failed.' }
    & $check -Win7 -GoExe $Sdk
    if ($LASTEXITCODE) { throw 'Windows 7 SDK failed.' }
    $sha = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash
    [IO.File]::Copy($zip, $final, $false)
    Assert-WinUIHash $final $sha
    $sum = Join-Path $work "$name.sha256"
    [IO.File]::WriteAllText($sum, "$sha  $name" + [Environment]::NewLine, [Text.Encoding]::ASCII)
    [IO.File]::Copy($sum, "$final.sha256", $false)
    "REVISION=$rev"
    "SOURCE=$final"
    "SHA256=$sha"
    "VERIFIED_TREE=$module"
}
finally {
    $env:GOPROXY = $oldProxy
    Pop-Location
}
