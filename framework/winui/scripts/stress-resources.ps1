param(
    [int]$Rounds = 1000,
    [ValidateSet('amd64', '386', 'all')]
    [string]$Arch = 'all',
    [string]$GoExe = 'go'
)
$ErrorActionPreference = 'Stop'
if ($Rounds -lt 1) { throw 'Rounds must be positive.' }
$GoExe = (Get-Command -Name $GoExe -CommandType Application -ErrorAction Stop).Source
$root = Split-Path -Parent $PSScriptRoot
if (!(Test-Path -LiteralPath (Join-Path $root 'go.mod') -PathType Leaf)) {
    throw 'Run stress-resources.ps1 from framework/winui (go.mod not found).'
}
$arches = if ($Arch -eq 'all') { @('amd64', '386') } else { @($Arch) }
$old = @{}
Push-Location -LiteralPath $root
try {
    foreach ($name in 'CGO_ENABLED','GOOS','GOARCH','GOTOOLCHAIN','GOWORK','WINUI_P17_STRESS_ROUNDS') {
        $old[$name] = [Environment]::GetEnvironmentVariable($name)
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOTOOLCHAIN = 'local'
    $env:GOWORK = 'off'
    $env:WINUI_P17_STRESS_ROUNDS = [string]$Rounds
    foreach ($arch in $arches) {
        $env:GOARCH = $arch
        Write-Output ("P17 stress start arch={0} requested={1} go={2}" -f $arch, $Rounds, $GoExe)
        $out = & $GoExe test -mod=readonly -v -count=1 `
            -run '^(TestP17ResourceStress|TestP17IdleReclaimDeadlineAndRestore)$' ./uitest 2>&1
        $code = $LASTEXITCODE
        foreach ($line in $out) { Write-Output $line }
        if ($code -ne 0) {
            throw ("P17 stress failed arch={0} exit={1} (see failing stage/round lines above)" -f $arch, $code)
        }
        $text = ($out | Out-String)
        $m = [regex]::Match($text, "P17 stress completed arch={0} rounds=(\d+)" -f [regex]::Escape($arch))
        if (!$m.Success) {
            throw ("P17 stress did not report completed rounds for arch={0}" -f $arch)
        }
        $actual = [int]$m.Groups[1].Value
        if ($actual -lt $Rounds) {
            throw ("P17 stress incomplete arch={0} requested={1} completed={2}" -f $arch, $Rounds, $actual)
        }
        if ($text -notmatch ("P17 reclaim arch={0} .*hidden_frame_equal=true restored_frame_equal=true" -f [regex]::Escape($arch))) {
            throw ("P17 reclaim deadline/restore check missing or failed arch={0}" -f $arch)
        }
        $samples = [regex]::Matches($text, "P17 sample arch={0} " -f [regex]::Escape($arch)).Count
        $need = [Math]::Max(1, [int][Math]::Floor($Rounds / 100))
        if ($samples -lt $need) {
            throw ("P17 stress samples insufficient arch={0} requested={1} samples={2} need={3}" -f $arch, $Rounds, $samples, $need)
        }
        Write-Output ("P17 stress summary arch={0} requested={1} completed={2} samples={3}" -f $arch, $Rounds, $actual, $samples)
    }
}
finally {
    foreach ($name in $old.Keys) {
        [Environment]::SetEnvironmentVariable($name, $old[$name])
    }
    Pop-Location
}
