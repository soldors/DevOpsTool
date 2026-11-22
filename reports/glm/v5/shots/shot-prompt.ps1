$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v5\glm-ui\.cache\shots-v5.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v5\glm-ui\reports\glm\v5\shots\after-ssh-prompt.png'
& (Join-Path $PSScriptRoot 'capture.ps1') -Exe $exe -Out $out -Module ssh -Theme light -Size 1440x900 -Dpi 96 -Extra @('-sshstate','prompt')
