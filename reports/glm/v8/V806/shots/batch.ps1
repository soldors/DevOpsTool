$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\long-run-v8\glm-modules\dist\opstool-v808.exe'
$out = 'D:\Codes\DevOpsTool\.cache\long-run-v8\glm-modules\reports\glm\v8\V806\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\long-run-v8\glm-modules\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out ("{0}.png" -f $name)) -Module $module -Theme $theme -Size $size -Dpi $dpi
}
Shot 'trace-light'   trace  light 1440x900 96
Shot 'trace-dark'    trace  dark  1440x900 96
Shot 'audit-light'   audit  light 1440x900 96
Shot 'audit-dark'    audit  dark  1440x900 96
Shot 'audit-500'     audit  light 1000x720 96
Shot 'audit-compact' audit  light 800x600 96
