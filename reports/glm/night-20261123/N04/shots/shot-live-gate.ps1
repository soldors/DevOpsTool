$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\dist\opstool-n04.exe'
$out = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\glm\night-20261123\N04\shots\live-gate-ssh.png'
$dir = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\dist\livedir'
New-Item -ItemType Directory -Force -Path $dir | Out-Null
& 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\codex\v4\capture.ps1' -Exe $exe -Out $out -Module ssh -Theme light -Size 1440x900 -Dpi 96 -Extra @('-live','-data-dir',$dir)
