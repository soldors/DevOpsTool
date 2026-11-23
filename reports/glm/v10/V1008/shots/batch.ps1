$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v10\glm-modules\dist\opstool-v10.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v10\glm-moduleseports\glm10\V1008\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\long-run-v10\glm-moduleseports\codex4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi
}
Shot 'assets-light'   assets light 1440x900 96
Shot 'assets-dark'    assets dark  1440x900 96
Shot 'assets-compact' assets light 800x600 96
Shot 'assets-dpi125'  assets light 1440x900 120
