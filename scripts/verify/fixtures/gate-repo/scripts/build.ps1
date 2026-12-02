param([string]$GoExe, [string]$Arch)
[System.IO.File]::WriteAllText((Join-Path $PSScriptRoot 'called.marker'), 'called')
exit 17
