$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules\dist\opstool-v702.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules\reports\glm\v7\V702\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi
}
Shot 'api-light'    api light 1440x900 96
Shot 'api-dark'     api dark  1440x900 96
Shot 'api-compact'  api light 800x600 96
Shot 'api-dpi125'   api light 1440x900 120
