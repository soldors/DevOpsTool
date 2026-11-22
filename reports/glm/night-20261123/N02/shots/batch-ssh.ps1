$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\dist\opstool-n02-mid.exe'
$out = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\glm\night-20261123\N02\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\codex\v4\capture.ps1'

function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi, [string[]]$extra = @()) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi -Extra $extra
}

Shot 'after-ssh.png'            ssh light 1440x900 96
Shot 'after-ssh-dark.png'       ssh dark  1440x900 96
Shot 'after-ssh-compact.png'    ssh light 1000x720 96
Shot 'after-ssh-prompt.png'     ssh light 1440x900 96 @('-sshstate','prompt')
Shot 'after-ssh-sftp.png'       ssh light 1440x900 96 @('-sshstate','sftp')
Shot 'after-trace.png'          trace light 1440x900 96
Shot 'after-audit.png'          audit light 1440x900 96
