param(
    [string]$GoExe = 'go',
    [switch]$Win7
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$script = Join-Path $root 'framework\winui\scripts\test-winui.ps1'
& $script -GoExe $GoExe -Win7:$Win7
