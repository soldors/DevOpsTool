$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules\dist\opstool-v706.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules\reports\glm\v7\V708\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi
}
Shot 'assets-light'   assets light 1440x900 96
Shot 'assets-dark'    assets dark  1440x900 96
Shot 'assets-compact' assets light 800x600 96
Shot 'assets-dpi125'  assets light 1440x900 120
