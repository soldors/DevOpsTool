$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v5\glm-ui\.cache\shots-base.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v5\glm-ui\reports\glm\v5\shots\before-{0}.png'
foreach ($m in @('api','ssh','trace','audit','assets')) {
    & (Join-Path $PSScriptRoot 'capture.ps1') -Exe $exe -Out ($out -f $m) -Module $m -Theme light -Size 1440x900 -Dpi 96
}
