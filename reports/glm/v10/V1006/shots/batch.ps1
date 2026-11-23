$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v10\glm-modules\dist\opstool-v10.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v10\glm-moduleseports\glm10\V1006\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\long-run-v10\glm-moduleseports\codex4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi
}
Shot 'trace-light'  trace  light 1440x900 96
Shot 'audit-light'  audit  light 1440x900 96
Shot 'audit-dark'   audit  dark  1440x900 96
Shot 'trace-compact' trace light 800x600 96
