$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\dist\opstool-n02-mid.exe'
$out = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\glm\night-20261123\N04\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi, [string[]]$extra = @()) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi -Extra $extra
}
# G150 API 状态组
Shot 'api-ok'      api light 1440x900 96 @('-apipreset','ok')
Shot 'api-err'     api light 1440x900 96 @('-apipreset','err')
Shot 'api-timeout' api light 1440x900 96 @('-apipreset','timeout')
Shot 'api-404'     api light 1440x900 96 @('-apipreset','404')
Shot 'api-compact' api light 1000x720 96
Shot 'api-auth'    api light 1440x900 96 @('-apiauth','basic')
# G155 live 门禁（-live + dataDir → SSH/五页不可用就地状态）
# G160 SFTP 状态组
Shot 'ssh-sftp'        ssh light 1440x900 96 @('-sshstate','sftp')
Shot 'ssh-disconnected' ssh light 1440x900 96 @('-sshstate','disconnected')
Shot 'ssh-form'        ssh light 1440x900 96 @('-sshstate','form')
Shot 'ssh-prompt'      ssh light 1440x900 96 @('-sshstate','prompt')
