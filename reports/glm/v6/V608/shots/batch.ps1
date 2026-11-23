$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v6\glm-modules\dist\opstool-v602-a.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v6\glm-modules\reports\glm\v6\V608\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\long-run-v6\glm-modules\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi
}
Shot 'assets-light'   assets light 1440x900 96
Shot 'assets-dark'    assets dark  1440x900 96
Shot 'assets-compact' assets light 800x600 96
Shot 'assets-dpi120'  assets light 1440x900 120
