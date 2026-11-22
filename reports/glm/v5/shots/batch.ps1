param(
    [Parameter(Mandatory)] [string]$Exe,
    [Parameter(Mandatory)] [string]$OutDir,
    [string]$Prefix = 'after'
)
$ErrorActionPreference = 'Stop'
$capt = Join-Path $PSScriptRoot 'capture.ps1'

function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi, [string[]]$extra = @()) {
    $out = Join-Path $OutDir ("{0}-{1}.png" -f $Prefix, $name)
    & $capt -Exe $Exe -Out $out -Module $module -Theme $theme -Size $size -Dpi $dpi -Extra $extra
}

# 浅色常规（六页）
Shot 'api'          api    light 1440x900 96
Shot 'ssh'          ssh    light 1440x900 96
Shot 'trace'        trace  light 1440x900 96
Shot 'audit'        audit  light 1440x900 96
Shot 'assets'       assets light 1440x900 96
# 深色样本
Shot 'api-dark'     api    dark  1440x900 96
Shot 'ssh-dark'     ssh    dark  1440x900 96
Shot 'trace-dark'   trace  dark  1440x900 96
Shot 'audit-dark'   audit  dark  1440x900 96
Shot 'assets-dark'  assets dark  1440x900 96
# 紧凑样本
Shot 'api-compact'     api    light 1000x720 96
Shot 'ssh-compact'     ssh    light 1000x720 96
Shot 'assets-compact'  assets light 1000x720 96
# DPI 模拟
Shot 'api-dpi120'   api    light 1440x900 120
Shot 'assets-dpi144' assets light 1440x900 144
# 状态样本（指纹确认 / SFTP 抽屉）
Shot 'ssh-prompt' ssh light 1440x900 96 @('-sshstate','prompt')
Shot 'ssh-sftp'   ssh light 1440x900 96 @('-sshstate','sftp')
Shot 'api-auth'   api light 1440x900 96 @('-apiauth','basic')
