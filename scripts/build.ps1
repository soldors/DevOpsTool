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
if ($Win7) {
    $win7Root = (& $GoExe env GOROOT | Select-Object -First 1)
    $win7Exec = if ($win7Root) { Join-Path $win7Root 'src\syscall\exec_windows.go' } else { '' }
    $win7Marker = $false
    if ($win7Exec -and (Test-Path -LiteralPath $win7Exec)) {
        $win7Marker = (Get-Content -Raw -LiteralPath $win7Exec -ErrorAction SilentlyContinue) -match 'isLegacyWin7ConsoleHandle'
    }
    if (-not $win7Marker) {
        throw 'Win7 build requires the XTLS/go-win7 patched Go toolchain; the supplied -GoExe is a standard Go without the Win7 console patch.'
    }
}
$project = Split-Path -Parent $PSScriptRoot
$targets = if ($Arch -eq 'all') { 'amd64', '386' } else { $Arch }
$outputRoot = $project
if ((Test-Path -LiteralPath (Join-Path $project '.git')) -and (Get-Command git -ErrorAction SilentlyContinue)) {
    $configured = git -C $project config --local --path --get opstool.projectDirectory
    if ($configured) { $outputRoot = (Resolve-Path -LiteralPath $configured).Path }
}
$dist = Join-Path $outputRoot 'dist'
if ($Win7) { $dist = Join-Path $dist 'win7' }
$outputDir = $dist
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
    foreach ($name in @('CGO_ENABLED', 'GOOS', 'GOARCH', 'GOTOOLCHAIN', 'GOWORK')) {
        $savedEnvironment[$name] = [Environment]::GetEnvironmentVariable($name)
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOTOOLCHAIN = 'local'
    $env:GOWORK = 'off'
    New-Item -ItemType Directory -Force -Path $dist | Out-Null
    Assert-OpsToolIntegrity $dist
    if ($Release) {
        if ($SkipGate -or $Arch -ne 'all') { throw 'Release requires both architectures and all gates.' }
        Assert-OpsToolReleaseEnvironment
        $revision = git rev-parse HEAD
        if ($LASTEXITCODE -ne 0) { throw 'Cannot identify release revision.' }
        $changes = git status --porcelain
        if ($LASTEXITCODE -ne 0 -or $changes) { throw 'Release requires a clean checkout.' }
        $folder = '{0}-{1}' -f $revision.Substring(0,12), (Get-Date -Format 'yyyyMMdd-HHmmss-fff')
        $outputDir = Join-Path $dist "releases\$folder"
        New-Item -ItemType Directory -Path $outputDir | Out-Null
        $hashes = @()
        Assert-OpsToolIntegrity $outputDir
    }
    & $GoExe version
    if ($LASTEXITCODE -ne 0) { throw 'Unable to run the selected Go toolchain.' }

    if (-not $SkipGate) {
        & (Join-Path $PSScriptRoot 'test-winui.ps1') -GoExe $GoExe -Win7:$Win7
        # Icon resources must match assets/opstool.ico before compiling; -check is read-only.
        & $GoExe run ./internal/cmd/genicon -check | Out-Host
        if ($LASTEXITCODE -ne 0) { throw 'Icon resource check failed; run go run ./internal/cmd/genicon.' }
        # Use the host architecture for the GDI runtime checks before cross-compiling.
        $env:GOARCH = $null
        $modalTests = @('TestAPIEnvBulkEditorUnavailableCannotSave','TestAPIEnvBulkModalEnterGuardAndCue',
                        'TestDynamicDPIOpenEnvBulkModal','TestRowDetailScrollKeepsFieldIdentity',
                        'TestRowDetailModalThemesAndDPIs','TestRowDetailModalFiltersWideTableCopiesCellAndJSON')
        $uiTests = @('TestUIIsolation','TestUISpecGate') + $modalTests
        $uiPattern = '^(' + ($uiTests -join '|') + ')$'
        $gate = & $GoExe test -count=1 -v -run $uiPattern ./cmd/opstool
        $gateExitCode = $LASTEXITCODE
        $gate | Write-Output
        if ($gateExitCode -ne 0 -or -not ($gate -match '^--- PASS: TestUIIsolation ') -or -not ($gate -match '^--- PASS: TestUISpecGate ')) {
            throw 'The UI specification gate did not pass.'
        }
        # 32-bit gate: syntax-compiles and exercises the 386-only atomic /
        # struct-layout paths on the host; builds alone cannot catch those.
        $env:GOARCH = '386'
        $pattern386 = '^(' + ($uiTests -join '|') + '|TestCompat386AtomicFieldAlignment|TestCompatWindowsVersionGate)$'
        $gate386 = & $GoExe test -count=1 -v -run $pattern386 ./cmd/opstool
        $gate386ExitCode = $LASTEXITCODE
        $gate386 | Write-Output
        if ($gate386ExitCode -ne 0 -or -not ($gate386 -match '^--- PASS: TestUIIsolation ') -or -not ($gate386 -match '^--- PASS: TestUISpecGate ') -or
            -not ($gate386 -match '^=== RUN\s+TestCompat386AtomicFieldAlignment\s*$') -or
            -not ($gate386 -match '^=== RUN\s+TestCompatWindowsVersionGate\s*$')) {
            throw 'The 386 UI specification gate did not pass.'
        }
        foreach ($test in $modalTests) {
            if (!($gate -match "^--- PASS: $test ") -or !($gate386 -match "^--- PASS: $test ")) {
                throw "Missing dual-architecture modal check: $test"
            }
        }
        $env:GOARCH = $null
        & $GoExe vet ./... | Out-Host
        if ($LASTEXITCODE -ne 0) {
            throw 'go vet failed.'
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
        # Keep the published pair together while either binary is in use.
        foreach ($suffix in 'x64', 'x86') {
            $binary = Join-Path $dist "$product-$suffix.exe"
            if (Get-Process -Name "$product-$suffix" -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $binary }) {
                Write-Warning "In use: $binary. Kept dist unchanged. Use the verified archive at $outputDir."
                return
            }
        }
        $files = @("$product-x64.exe", "$product-x86.exe", 'THIRD_PARTY_NOTICES.txt', 'SHA256SUMS.txt', 'REVISION.txt')
        foreach ($name in $files) {
            $file = Get-Item -LiteralPath (Join-Path $outputDir $name)
            $dest = Join-Path $dist $name
            Copy-Item -LiteralPath $file.FullName -Destination $dest -Force
            if ($file.Extension -eq '.exe') { Assert-OpsToolIntegrity $dest }
            if ((Get-FileHash -LiteralPath $dest).Hash -ne (Get-FileHash -LiteralPath $file.FullName).Hash) {
                throw "Published file mismatch: $dest"
            }
        }

        Write-Output "Published to: $dist"
    }
}
finally {
    foreach ($name in $savedEnvironment.Keys) {
        [Environment]::SetEnvironmentVariable($name, $savedEnvironment[$name])
    }
    Pop-Location
}
