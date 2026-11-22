$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\dist\opstool-n08.exe'
$out = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\glm\night-20261123\N08\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\codex\v4\capture.ps1'
& $capt -Exe $exe -Out (Join-Path $out 'api-err-dark.png') -Module api -Theme dark -Size 1440x900 -Dpi 96 -Extra @('-apipreset','err')
& $capt -Exe $exe -Out (Join-Path $out 'ssh-disconnected-dark.png') -Module ssh -Theme dark -Size 1000x720 -Dpi 96 -Extra @('-sshstate','disconnected')
& $capt -Exe $exe -Out (Join-Path $out 'api-narrow-err.png') -Module api -Theme light -Size 800x600 -Dpi 96 -Extra @('-apipreset','err')
& $capt -Exe $exe -Out (Join-Path $out 'ssh-prompt-recovery.png') -Module ssh -Theme light -Size 1440x900 -Dpi 96 -Extra @('-sshstate','prompt')
