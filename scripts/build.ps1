param(
    [string]$GoExe = 'go',
    [ValidateSet('amd64', '386', 'all')]
    [string]$Arch = 'all',
    [switch]$Win7,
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

Push-Location -LiteralPath $project
try {
    foreach ($name in @('CGO_ENABLED', 'GOOS', 'GOARCH', 'GOTOOLCHAIN')) {
        $savedEnvironment[$name] = [Environment]::GetEnvironmentVariable($name)
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOTOOLCHAIN = 'local'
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
        New-Item -ItemType Directory -Force -Path $outputDir | Out-Null
        & $GoExe build -trimpath -ldflags $linkFlags -o $output ./cmd/opstool
        if ($LASTEXITCODE -ne 0) { throw "Build failed for windows/$target." }
        Write-Output (Get-Item -LiteralPath $output).FullName
    }
    Copy-Item -LiteralPath 'THIRD_PARTY_NOTICES.txt' -Destination $outputDir
}
finally {
    foreach ($name in $savedEnvironment.Keys) {
        [Environment]::SetEnvironmentVariable($name, $savedEnvironment[$name])
    }
    Pop-Location
}
