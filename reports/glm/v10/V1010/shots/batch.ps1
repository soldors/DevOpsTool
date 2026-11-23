$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v10\glm-modules\dist\opstool-v10.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v10\glm-modules\reports\glm\v10\V1010\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\long-run-v10\glm-modules\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi
}
Shot 'final-api-light'    api    light 1440x900 96
Shot 'final-ssh-light'    ssh    light 1440x900 96
Shot 'final-trace-light'  trace  light 1440x900 96
Shot 'final-audit-light'  audit  light 1440x900 96
Shot 'final-assets-light' assets light 1440x900 96
Shot 'final-api-dark'     api    dark  1440x900 96
Shot 'final-api-dpi120'   api    light 1440x900 120
Shot 'final-api-dpi144'   api    light 1440x900 144
Shot 'final-api-compact'  api    light 800x600 96
Shot 'final-assets-dpi125' assets light 1440x900 120
