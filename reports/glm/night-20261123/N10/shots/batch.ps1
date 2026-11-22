$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\dist\opstool-n10.exe'
$out = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\glm\night-20261123\N10\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi
}
# G232/G235 终版矩阵：五页浅色（N08 终码）+ 五页深色 + DPI 抽样
Shot 'final-api-light'     api    light 1440x900 96
Shot 'final-ssh-light'     ssh    light 1440x900 96
Shot 'final-trace-light'   trace  light 1440x900 96
Shot 'final-audit-light'   audit  light 1440x900 96
Shot 'final-assets-light'  assets light 1440x900 96
Shot 'final-api-dark'      api    dark  1440x900 96
Shot 'final-ssh-dark'      ssh    dark  1440x900 96
Shot 'final-trace-dark'    trace  dark  1440x900 96
Shot 'final-audit-dark'    audit  dark  1440x900 96
Shot 'final-assets-dark'   assets dark  1440x900 96
Shot 'final-api-dpi120'    api    light 1440x900 120
Shot 'final-assets-dpi144' assets light 1440x900 144
Shot 'final-api-compact'   api    light 1000x720 96
Shot 'final-assets-compact' assets light 800x600 96
