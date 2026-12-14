param(
    [string]$GoExe = 'go',
    [ValidateSet('amd64', '386', 'all')]
    [string]$Arch = 'all',
    [switch]$Win7,
    [switch]$Release,
    [switch]$SkipGate
)

$ErrorActionPreference = 'Stop'
if ($Win7 -and -not $PSBoundParameters.ContainsKey('GoExe')) {
    throw 'Pass the Windows 7 patched Go executable with -GoExe.'
}
$GoExe = (Get-Command -Name $GoExe -CommandType Application -ErrorAction Stop).Source
$project = Split-Path -Parent $PSScriptRoot
$targets = if ($Arch -eq 'all') { 'amd64', '386' } else { $Arch }
$outputDir = if ($Win7) { 'dist/win7' } else { 'dist' }
$product = if ($Win7) { 'OpsTool-Win7' } else { 'OpsTool-Demo' }
$linkFlags = '-H=windowsgui -s -w'
$savedEnvironment = @{}

function Assert-OpsToolReleaseEnvironment {
    foreach ($name in 'TEMP', 'TMP') {
        $expected = [Environment]::GetEnvironmentVariable($name, 'User')
        if (-not $expected) { $expected = [Environment]::GetEnvironmentVariable($name, 'Machine') }
        $actual = [Environment]::GetEnvironmentVariable($name)
        if (-not $actual -or -not $expected -or
            [IO.Path]::GetFullPath($actual).TrimEnd('\') -ne [IO.Path]::GetFullPath($expected).TrimEnd('\')) {
            throw "Release requires the Windows default $name."
        }
    }
    if ($env:LOCALAPPDATA -ne [Environment]::GetFolderPath('LocalApplicationData')) {
        throw 'Release requires the default user profile.'
    }
}

function Assert-OpsToolIntegrity([string]$Path) {
    $targetArch = $env:GOARCH
    try {
        $env:GOARCH = $null
        & $GoExe run ./internal/cmd/releasecheck $Path
        if ($LASTEXITCODE -ne 0) { throw "Output integrity check failed: $Path" }
    } finally {
        $env:GOARCH = $targetArch
    }
}

function Test-OpsToolRelease([string]$File) {
    Assert-OpsToolReleaseEnvironment
    foreach ($check in @(@('-smoke','-render','gdi'), @('-smoke','-module','ssh'),
                          @('-smoke','-module','api'), @('-smoke','-module','assets'), @('-workspace-check'))) {
        # Piping a GUI binary makes PowerShell wait for this exact process.
        & $File @check | Out-Host
        if ($LASTEXITCODE -ne 0) { throw "Failed: $File $check (exit $LASTEXITCODE)" }
        Write-Output "PASS $File $check"
    }
}

Push-Location -LiteralPath $project
try {
    foreach ($name in @('CGO_ENABLED', 'GOOS', 'GOARCH', 'GOTOOLCHAIN')) {
        $savedEnvironment[$name] = [Environment]::GetEnvironmentVariable($name)
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOTOOLCHAIN = 'local'
    if ($Release) {
        if ($SkipGate -or $Arch -ne 'all') { throw 'Release requires both architectures and all gates.' }
        Assert-OpsToolReleaseEnvironment
        $revision = git rev-parse HEAD
        if ($LASTEXITCODE -ne 0) { throw 'Cannot identify release revision.' }
        $changes = git status --porcelain
        if ($LASTEXITCODE -ne 0 -or $changes) { throw 'Release requires a clean checkout.' }
        $folder = '{0}-{1}' -f $revision.Substring(0,12), (Get-Date -Format 'yyyyMMdd-HHmmss-fff')
        $outputDir = Join-Path $env:LOCALAPPDATA "OpsTool\releases\$folder"
        New-Item -ItemType Directory -Path $outputDir | Out-Null
        $hashes = @()
    } else {
        New-Item -ItemType Directory -Force -Path $outputDir | Out-Null
    }
    Assert-OpsToolIntegrity $outputDir
    & $GoExe version
    if ($LASTEXITCODE -ne 0) { throw 'Unable to run the selected Go toolchain.' }

    if (-not $SkipGate) {
        # Use the host architecture for the GDI runtime checks before cross-compiling.
        $env:GOARCH = $null
        $gate = & $GoExe test -count=1 -v -run '^TestUISpecGate$' ./cmd/opstool
        $gateExitCode = $LASTEXITCODE
        $gate | Write-Output
        if ($gateExitCode -ne 0 -or -not ($gate -match '^=== RUN\s+TestUISpecGate\s*$')) {
            throw 'The UI specification gate did not pass.'
        }
    }

    foreach ($target in $targets) {
        $env:GOARCH = $target
        $suffix = if ($target -eq 'amd64') { 'x64' } else { 'x86' }
        $output = "$outputDir/$product-$suffix.exe"
        & $GoExe build -trimpath -ldflags $linkFlags -o $output ./cmd/opstool
        if ($LASTEXITCODE -ne 0) { throw "Build failed for windows/$target." }
        $exe = (Get-Item -LiteralPath $output).FullName
        Assert-OpsToolIntegrity $exe
        if ($Release) {
            Test-OpsToolRelease $exe
            $hashes += '{0}  {1}' -f (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash, (Split-Path -Leaf $exe)
        }
        Write-Output $exe
    }
    Copy-Item -LiteralPath 'THIRD_PARTY_NOTICES.txt' -Destination $outputDir
    if ($Release) {
        Set-Content -LiteralPath (Join-Path $outputDir 'REVISION.txt') -Value $revision -Encoding ascii
        Set-Content -LiteralPath (Join-Path $outputDir 'SHA256SUMS.txt') -Value $hashes -Encoding ascii
        Write-Output "Verified release: $outputDir"
    }
}
finally {
    foreach ($name in $savedEnvironment.Keys) {
        [Environment]::SetEnvironmentVariable($name, $savedEnvironment[$name])
    }
    Pop-Location
}
