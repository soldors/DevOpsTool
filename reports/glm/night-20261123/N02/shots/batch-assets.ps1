$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\dist\opstool-n02-mid.exe'
$out = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\glm\night-20261123\N02\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out "$name.png") -Module $module -Theme $theme -Size $size -Dpi $dpi
}
Shot 'after-assets-wide'    assets light 1700x1000 96
Shot 'after-assets-compact' assets light 1000x720 96
Shot 'after-assets-narrow'  assets light 800x600  96
Shot 'after-api-narrow'     api light 800x600 96
