<#
.SYNOPSIS
M3 build acceptance: reuse scripts/build.ps1, then verify PE architecture,
file length, SHA256 and -smoke -render gdi exit codes for BOTH architectures.
A manifest binds each artifact to the source SHA, exact build params and
toolchain. Pre-existing artifacts can never be counted as a fresh build.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)][string]$Tree,
    [Parameter(Mandatory=$true)][string]$CandidateSha,
    [Parameter(Mandatory=$true)][string]$OutputDir,
    [string]$GoExe = 'go',
    [int]$SmokeTimeoutSec = 30,
    [switch]$Win7,
    [string]$GoExeWin7 = ''
)
$ErrorActionPreference = 'Stop'
$lib = Join-Path $PSScriptRoot 'lib.ps1'
. $lib
Normalize-ProxyEnv
$env:GOTOOLCHAIN = 'local'

$Tree = (Resolve-Path -LiteralPath $Tree).Path
$check = Test-TreeMatches -Tree $Tree -ExpectedSha $CandidateSha
if (-not $check.Ok) { Write-Hy4 "BAD_INPUT HEAD=$($check.Head) expected=$CandidateSha"; exit $script:HY4_EXIT.BAD_INPUT }
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
$buildLog = Join-Path $OutputDir 'build.log'
$distDir = Join-Path $Tree 'dist'
if ($Win7) { $distDir = Join-Path $Tree 'dist/win7' }

# ---- Snapshot pre-existing artifacts BEFORE build (must not be counted) ----
$product = if ($Win7) { 'OpsTool-Win7' } else { 'OpsTool-Demo' }
$preExisting = @{}
foreach ($suffix in @('x64','x86')) {
    $f = Join-Path $distDir "$product-$suffix.exe"
    if (Test-Path -LiteralPath $f) {
        $preExisting[$suffix] = [pscustomobject]@{
            Path=$f; Length=(Get-Item $f).Length; SHA256=(Get-Sha256 $f)
            LastWriteUtc=(Get-Item $f).LastWriteTimeUtc.ToString('o')
        }
    }
}
$buildStart = [DateTime]::UtcNow

# ---- Invoke the existing build script as the single compile entry ----------
$buildScript = Join-Path $Tree 'scripts/build.ps1'
$goResolved = (Get-Command -Name $GoExe -CommandType Application -ErrorAction Stop).Source
$buildArgs = @('-GoExe',$goResolved,'-Arch','all')
if ($Win7) {
    if ([string]::IsNullOrEmpty($GoExeWin7)) { Write-Hy4 'BAD_INPUT -Win7 requires -GoExeWin7'; exit $script:HY4_EXIT.BAD_INPUT }
    $buildArgs += @('-Win7','-GoExe',$GoExeWin7)
}
Write-Hy4 "build start: $buildScript (GoExe=$goResolved Win7=$Win7)"
# Call the existing build script directly (same compile entry); capture its
# output without spawning a nested shell.
$oldEap = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
$out = & $buildScript -GoExe $goResolved -Arch 'all' $(if ($Win7) { @('-Win7','-GoExe',$GoExeWin7) } else { @() }) 2>&1
$buildExit = $LASTEXITCODE
$ErrorActionPreference = $oldEap
[System.IO.File]::WriteAllLines($buildLog, [string[]]$out)
$buildEnd = [DateTime]::UtcNow
Write-Hy4 "build exit=$buildExit"

# ---- Verify each artifact -------------------------------------------------
function Get-PeMachine {
    param([string]$Path)
    $fs = [System.IO.File]::OpenRead($Path)
    try {
        $br = New-Object System.IO.BinaryReader($fs)
        $fs.Position = 0
        if ($br.ReadUInt16() -ne 0x5A4D) { return 'NOT_PE' }
        $fs.Position = 0x3C
        $peOff = $br.ReadUInt32()
        $fs.Position = $peOff
        if ($br.ReadUInt32() -ne 0x00004550) { return 'BAD_PE_SIG' }
        return ('0x{0:X4}' -f $br.ReadUInt16())   # 0x8664=amd64, 0x014c=386
    } finally { $fs.Dispose() }
}

$artifacts = @()
$smokeResults = @()
foreach ($suffix in @('x64','x86')) {
    $f = Join-Path $distDir "$product-$suffix.exe"
    if (-not (Test-Path -LiteralPath $f)) {
        $artifacts += [pscustomobject]@{ Arch=$suffix; Path=$f; Fresh=$false; Error='missing' }
        continue
    }
    $item = Get-Item -LiteralPath $f
    $fresh = $item.LastWriteTimeUtc -ge $buildStart.AddSeconds(-2)
    # A fresh build must replace the old file: require a changed mtime or hash
    # when a pre-existing artifact with the same path was present.
    if ($preExisting.ContainsKey($suffix)) {
        $old = $preExisting[$suffix]
        $fresh = $fresh -and ($item.LastWriteTimeUtc -ne [DateTime]::Parse($old.LastWriteUtc))
    }
    $machine = Get-PeMachine -Path $f
    $sha = Get-Sha256 -Path $f
    $expectedMachine = if ($suffix -eq 'x64') { '0x8664' } else { '0x014C' }
    $artifacts += [pscustomobject]@{
        Arch=$suffix; Path=$f; Fresh=$fresh; Machine=$machine; ExpectedMachine=$expectedMachine
        Length=$item.Length; SHA256=$sha; LastWriteUtc=$item.LastWriteTimeUtc.ToString('o')
        PreExistingSHA256=$(if ($preExisting.ContainsKey($suffix)) { $preExisting[$suffix].SHA256 } else { $null })
    }

    # Smoke: run the built EXE with -smoke -render gdi, bounded by a hard timeout.
    $smokeLog = Join-Path $OutputDir "smoke-$suffix.log"
    $smokeArgs = @('-smoke','-render','gdi')
    $p = Start-Process -FilePath $f -ArgumentList $smokeArgs -WorkingDirectory $Tree `
        -RedirectStandardOutput $smokeLog -RedirectStandardError ($smokeLog + '.err') `
        -PassThru -WindowStyle Hidden
    $pid0 = $p.Id; $to = $false; $exitSource = 'process'
    if (-not $p.WaitForExit(($SmokeTimeoutSec*1000))) {
        $to = $true; taskkill /PID $pid0 /T /F 2>$null | Out-Null; $code = 'KILLED_TIMEOUT'
    } else {
        $p.WaitForExit(); $p.Refresh(); $code = $p.ExitCode
    }
    $smokeOut = ''
    if (Test-Path $smokeLog) { $smokeOut = (Get-Content $smokeLog -Raw -ErrorAction SilentlyContinue).Trim() }
    # Some hosts do not surface ExitCode on a redirected hidden child. Fall back
    # to the self-test's own PASS/FAIL marker and record the source honestly.
    if (-not $to -and $null -eq $code) {
        $exitSource = 'self-test-marker'
        if ($smokeOut -match 'FAIL') { $code = 1 }
        elseif ($smokeOut -match 'PASS') { $code = 0 }
        else { $code = 'UNKNOWN' }
    }
    $smokeResults += [pscustomobject]@{ Arch=$suffix; Pid=$pid0; ExitCode=$code; ExitCodeSource=$exitSource; TimedOut=$to; Log=$smokeLog; Output=$smokeOut }
    Write-Hy4 "smoke $suffix exit=$code source=$exitSource timeout=$to"
}

$goVer = (& $GoExe version 2>$null | Select-Object -First 1)
$manifest = [pscustomobject]@{
    Tool='hy4-build-acceptance'; Version=$script:HY4_VERSION
    GeneratedAt=(Get-Date).ToString('o')
    SourceSHA=$check.Head; CandidateSha=$CandidateSha; Tree=$Tree
    BuildScript='scripts/build.ps1'; BuildArgs=($buildArgs -join ' ')
    GoExe=$goResolved; GoVersion=$goVer; Win7=$Win7
    BuildStartUtc=$buildStart.ToString('o'); BuildEndUtc=$buildEnd.ToString('o'); BuildExit=$buildExit
    PreExisting=$preExisting
    Artifacts=@($artifacts); Smoke=@($smokeResults)
}
[System.IO.File]::WriteAllText((Join-Path $OutputDir 'build-manifest.json'), ($manifest | ConvertTo-Json -Depth 10))

$bad = 0
foreach ($a in $artifacts) {
    if (-not $a.Fresh -or $a.Machine -ne $a.ExpectedMachine -or -not $a.SHA256) { $bad++ }
}
foreach ($s in $smokeResults) { if ($s.TimedOut -or $s.ExitCode -ne 0) { $bad++ } }
if ($buildExit -ne 0) { $bad++ }
Write-Hy4 "build-acceptance bad=$bad artifacts=$($artifacts.Count) smoke=$($smokeResults.Count)"
if ($bad -gt 0) { exit $script:HY4_EXIT.FAIL }
exit $script:HY4_EXIT.PASS
