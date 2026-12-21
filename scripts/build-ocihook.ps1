param(
    [ValidateSet('amd64', '386', 'all')]
    [string]$Arch = 'all'
)
$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent $PSScriptRoot
$native = Join-Path $project 'native\ocihook'
$assets = Join-Path $project 'internal\adapters\tracer\ocihook\assets'
$testdata = Join-Path $project 'internal\adapters\tracer\ocihook\testdata'
$targets = if ($Arch -eq 'all') { '386', 'amd64' } else { @($Arch) }

$vswhere = 'C:\Program Files (x86)\Microsoft Visual Studio\Installer\vswhere.exe'
$vs = $null
if (Test-Path -LiteralPath $vswhere) {
    $vs = & $vswhere -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
}
if (-not $vs) {
    $candidate = 'C:\Program Files\Microsoft Visual Studio\2022\Community'
    if (Test-Path -LiteralPath (Join-Path $candidate 'VC\Auxiliary\Build\vcvars64.bat')) { $vs = $candidate }
}
if (-not $vs) { throw 'Visual Studio C++ tools were not found (vcvars64.bat missing).' }
$vs = ($vs | Select-Object -First 1).Trim()
$vcvars64 = Join-Path $vs 'VC\Auxiliary\Build\vcvars64.bat'
$vcvars32 = Join-Path $vs 'VC\Auxiliary\Build\vcvars32.bat'
$dumpbin = Get-ChildItem (Join-Path $vs 'VC\Tools\MSVC') -Directory | Sort-Object Name -Descending |
    ForEach-Object { Join-Path $_.FullName 'bin\Hostx64\x64\dumpbin.exe' } | Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
if (-not $dumpbin) { throw 'dumpbin.exe not found.' }

$minhook = @(
    'third_party\minhook\src\buffer.c', 'third_party\minhook\src\hook.c',
    'third_party\minhook\src\trampoline.c', 'third_party\minhook\src\hde\hde32.c',
    'third_party\minhook\src\hde\hde64.c'
)
$hookSrc = @(
    'src\dllmain.cpp', 'src\hooks_oci.cpp', 'src\stmt_table.cpp', 'src\bind_decoder.cpp',
    'src\nls_codec.cpp', 'src\ring_queue.cpp', 'src\pipe_client.cpp'
)
$common = '/nologo /O2 /MT /EHa /std:c++17 /utf-8 /D_WIN32_WINNT=0x0601 /DWINVER=0x0601 /DUNICODE /D_UNICODE /Iinclude /Isrc /Ithird_party\minhook\include'

function Invoke-NativeBuild([string]$cfg, [string]$vcvars, [string]$arch) {
    $buildRoot = Join-Path $native "build\$arch"
    $mockDir = Join-Path $buildRoot 'mock'
    New-Item -ItemType Directory -Force -Path $buildRoot, $mockDir, (Join-Path $assets $arch), (Join-Path $testdata $arch) | Out-Null
    $hookName = "opstool_ocihook_$arch.dll"
    $cmd = @()
    $cmd += '@echo off'
    $cmd += "cd /d `"$native`""
    $cmd += "call `"$vcvars`" >nul"
    if ($LASTEXITCODE -eq $null) { }
    $cmd += 'if errorlevel 1 exit /b 11'
    $cmd += "cl $common /LD /Fe:`"$buildRoot\\$hookName`" /Fo:`"$buildRoot\\`" $($hookSrc -join ' ') $($minhook -join ' ') /link /OUT:`"$buildRoot\\$hookName`" /PDB:NONE /IGNORE:4099 user32.lib advapi32.lib"
    $cmd += 'if errorlevel 1 exit /b 12'
    $mockCommon = '/nologo /O2 /MT /EHa /std:c++17 /utf-8 /D_WIN32_WINNT=0x0601 /DWINVER=0x0601 /DUNICODE /D_UNICODE /Iinclude'
    $cmd += "cl $mockCommon /LD /Fe:`"$buildRoot\\mock\\oci.dll`" /Fo:`"$mockDir\\`" test\\mock_oci.cpp /link /OUT:`"$buildRoot\\mock\\oci.dll`" /PDB:NONE /IMPLIB:`"$mockDir\\oci.lib`" user32.lib"
    $cmd += 'if errorlevel 1 exit /b 14'
    $cmd += "cl $mockCommon /Fe:`"$buildRoot\\mock\\mock_client.exe`" /Fo:`"$buildRoot\\mock\\mock_client.exe.obj`" test\\mock_client.cpp /link /SUBSYSTEM:CONSOLE /PDB:NONE /IMPLIB:`"$mockDir\\mock_client.lib`""
    $cmd += 'if errorlevel 1 exit /b 15'
    $cmd += 'exit /b 0'
    # Build inside native/ocihook so relative sources and headers resolve.
    $cmdPath = Join-Path $buildRoot "build_$arch.cmd"
    Set-Content -LiteralPath $cmdPath -Value $cmd -Encoding ASCII
    Push-Location $native
    try {
        & cmd.exe /d /c "`"$cmdPath`""
        $code = $LASTEXITCODE
    } finally { Pop-Location }
    if ($code -ne 0) { throw "ocihook native build failed for ${arch} (exit $code)" }
    $hookOut = Join-Path $buildRoot $hookName
    Copy-Item -LiteralPath $hookOut -Destination (Join-Path $assets $arch) -Force
    Copy-Item -LiteralPath (Join-Path $mockDir 'oci.dll') -Destination (Join-Path $testdata $arch) -Force
    Copy-Item -LiteralPath (Join-Path $mockDir 'mock_client.exe') -Destination (Join-Path $testdata $arch) -Force
    # Static CRT audit: these imports must be absent.
    $imports = & $dumpbin /imports $hookOut | Out-String
    foreach ($forbidden in 'VCRUNTIME', 'MSVCP', 'UCrtBase', 'api-ms-win-crt') {
        if ($imports -match $forbidden) { throw "Hook DLL depends on external CRT: $forbidden ($hookOut)" }
    }
    Write-Output "built $arch hook: $((Get-Item -LiteralPath $hookOut).Length) bytes"
}

function Build-Injector {
    $injectorDir = Join-Path $native 'build\injector'
    $output = Join-Path $injectorDir 'opstool_ociinject_386.exe'
    New-Item -ItemType Directory -Force -Path $injectorDir, (Join-Path $assets 'amd64') | Out-Null
    $cmd = @()
    $cmd += '@echo off'
    $cmd += "cd /d `"$native`""
    $cmd += "call `"$vcvars32`" >nul"
    $cmd += 'if errorlevel 1 exit /b 21'
    $cmd += "cl $common /Fe:`"$output`" /Fo:`"$injectorDir\\`" injector32\\main.cpp /link /SUBSYSTEM:CONSOLE /PDB:NONE"
    $cmd += 'if errorlevel 1 exit /b 22'
    $cmd += 'exit /b 0'
    $cmdPath = Join-Path $injectorDir 'build_injector.cmd'
    Set-Content -LiteralPath $cmdPath -Value $cmd -Encoding ASCII
    Push-Location $native
    try {
        & cmd.exe /d /c "`"$cmdPath`""
        $code = $LASTEXITCODE
    } finally { Pop-Location }
    if ($code -ne 0) { throw "32-bit injector build failed (exit $code)" }
    Copy-Item -LiteralPath $output -Destination (Join-Path $assets 'amd64') -Force
    Write-Output "built 32-bit injector: $((Get-Item -LiteralPath $output).Length) bytes"
}

if ($targets -contains 'amd64') { Build-Injector }
foreach ($arch in $targets) {
    if ($arch -eq 'amd64') { Invoke-NativeBuild 'amd64' $vcvars64 'amd64' }
    else { Invoke-NativeBuild '386' $vcvars32 '386' }
}
