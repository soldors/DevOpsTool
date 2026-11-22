$ErrorActionPreference = 'Stop'
$exe = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\dist\opstool-n02-mid.exe'
$out = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\glm\night-20261123\N02\shots'
$capt = 'D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui\reports\codex\v4\capture.ps1'
function Shot([string]$name, [string]$module, [string]$theme, [string]$size, [int]$dpi) {
    & $capt -Exe $exe -Out (Join-Path $out "$name.png") -Module $module -Theme $theme -Size $size -Dpi $dpi
}
# 模拟 DPI 组（120/144；size 由脚本按 DPI 放大客户区记录在输出行）
Shot 'dpi120-api'     api    light 1440x900 120
Shot 'dpi120-assets'  assets light 1440x900 120
Shot 'dpi144-api'     api    light 1440x900 144
Shot 'dpi144-ssh'     ssh    light 1440x900 144
Shot 'dpi120-trace-dark' trace dark 1440x900 120
