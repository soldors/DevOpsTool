$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules\dist\opstool-v702.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules\reports\glm\v7\V704\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi, [string[]]$extra = @()) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi -Extra $extra
}
Shot 'ssh-light'        ssh light 1440x900 96
Shot 'ssh-dark'         ssh dark  1440x900 96
Shot 'ssh-two-sessions' ssh light 1440x900 96
Shot 'ssh-prompt'       ssh light 1440x900 96 @('-sshstate','prompt')
Shot 'ssh-sftp'         ssh light 1440x900 96 @('-sshstate','sftp')
Shot 'ssh-disconnected' ssh light 1000x720 96 @('-sshstate','disconnected')
Shot 'ssh-compact'      ssh light 800x600 96
Shot 'ssh-dpi125'       ssh light 1440x900 120
